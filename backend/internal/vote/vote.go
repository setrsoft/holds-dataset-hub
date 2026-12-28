// Package vote stores the votes on holds and counts the results. A vote belongs to a visitor
// (a browser without an account, recognized by a cookie whose token is only stored as its hash)
// or to an account (a person who logged in). Imported votes of the old website belong to nobody.
package vote

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/setrsoft/holds-dataset-hub/backend/internal/catalogue"
)

// Errors returned by Cast and HoldState.
var (
	ErrNotFound      = errors.New("hold not found")
	ErrInvalid       = errors.New("invalid vote")
	ErrLoginRequired = errors.New("login required: the visitor used all 5 votes")
	ErrTooMany       = errors.New("too many visitors from one address")
)

// maxVotesPerVisitor is how many holds a visitor without an account can vote on.
const maxVotesPerVisitor = 5

// maxValueChars is the longest accepted value of a vote field.
const maxValueChars = 100

// Values are the four fields of a vote. A nil field means no opinion.
type Values struct {
	Manufacturer *string `json:"manufacturer"`
	Model        *string `json:"model"`
	Type         *string `json:"type"`
	Size         *string `json:"size"`
}

// List returns the values in the order of Fields.
func (v Values) List() [4]*string {
	return [4]*string{v.Manufacturer, v.Model, v.Type, v.Size}
}

// Fields are the names of the values.
var Fields = [4]string{"manufacturer", "model", "type", "size"}

// Count is one value with how many votes it got. Only maintainers get hidden values.
type Count struct {
	Value  string `json:"value"`
	Votes  int    `json:"votes"`
	Hidden bool   `json:"hidden,omitempty"`
}

// Results holds the vote counts of the four fields of a hold. Spellings that differ only in
// case count together and are shown with the most used spelling.
type Results struct {
	Manufacturer []Count `json:"manufacturer"`
	Model        []Count `json:"model"`
	Type         []Count `json:"type"`
	Size         []Count `json:"size"`
}

// List returns the counts in the order of Fields.
func (r Results) List() [4][]Count {
	return [4][]Count{r.Manufacturer, r.Model, r.Type, r.Size}
}

// Response is the answer of the voting endpoints. Mine is nil when the voter has not voted on
// the hold. VotesLeft is nil for an account (no limit) and a number for a visitor.
type Response struct {
	Results   Results `json:"results"`
	Mine      *Values `json:"mine"`
	VotesLeft *int    `json:"votes_left"`
}

// Store reads and writes votes in the database.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore returns a store on the given pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// VisitorByHash returns the id of the visitor with this token hash, or false when there is none.
func (s *Store) VisitorByHash(ctx context.Context, hash []byte) (int64, bool, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT id FROM visitor WHERE token_hash = $1`, hash).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// Voter identifies who casts a vote. ID is the visitor or account id; IsAccount says which one.
// The zero value means nobody. An account has no limit on votes; a visitor is limited to 5
// holds.
type Voter struct {
	ID        int64
	IsAccount bool
}

// column returns the vote table column that identifies the voter.
func (v Voter) column() string {
	if v.IsAccount {
		return "account_id"
	}
	return "visitor_id"
}

// Cast saves or changes the vote on a hold and returns the state of the hold after the vote.
// One vote per hold and voter: casting again changes it, and casting without any value removes
// it. When the voter is zero (nobody), a new visitor with tokenHash is created; the caller sets
// the cookie only after Cast succeeds.
//
// The visitor's row is locked in the transaction, so that votes arriving at the same time are
// serialized here and the limit of 5 holds cannot be exceeded. A hold that is not part of the
// newest sync cannot be voted on. A visitor that no longer exists (removed by a login) gets
// ErrLoginRequired.
func (s *Store) Cast(ctx context.Context, holdID int64, voter Voter, tokenHash []byte, values Values) (Response, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Response{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	isNewVisitor := voter.ID == 0 && !voter.IsAccount
	if isNewVisitor {
		if err := tx.QueryRow(ctx, `INSERT INTO visitor (token_hash) VALUES ($1) RETURNING id`, tokenHash).Scan(&voter.ID); err != nil {
			return Response{}, err
		}
	}
	if !voter.IsAccount {
		var locked int64
		if err := tx.QueryRow(ctx, `SELECT id FROM visitor WHERE id = $1 FOR UPDATE`, voter.ID).Scan(&locked); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				// The visitor was removed by a login; the person must log in again.
				return Response{}, ErrLoginRequired
			}
			return Response{}, err
		}
	}

	exists, err := catalogue.HasHold(ctx, tx, holdID)
	if err != nil {
		return Response{}, err
	}
	if !exists {
		return Response{}, ErrNotFound
	}

	cleaned, err := CleanValues(ctx, tx, values)
	if err != nil {
		return Response{}, err
	}

	column := voter.column()
	if !voter.IsAccount {
		held, err := votedHoldIDs(ctx, tx, column, voter.ID)
		if err != nil {
			return Response{}, err
		}
		if !held[holdID] && len(held) >= maxVotesPerVisitor {
			return Response{}, ErrLoginRequired
		}
	}

	if cleaned == (Values{}) {
		removed, err := tx.Exec(ctx, `DELETE FROM vote WHERE hold_id = $1 AND `+column+` = $2`, holdID, voter.ID)
		if err != nil {
			return Response{}, err
		}
		if removed.RowsAffected() == 0 {
			return Response{}, ErrInvalid
		}
	} else if _, err := tx.Exec(ctx, `INSERT INTO vote (hold_id, `+column+`, manufacturer, model, type, size, imported)
		VALUES ($1, $2, $3, $4, $5, $6, false)
		ON CONFLICT (hold_id, `+column+`) DO UPDATE SET
			manufacturer = EXCLUDED.manufacturer, model = EXCLUDED.model,
			type = EXCLUDED.type, size = EXCLUDED.size, updated_at = now()`,
		holdID, voter.ID, cleaned.Manufacturer, cleaned.Model, cleaned.Type, cleaned.Size); err != nil {
		return Response{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Response{}, err
	}
	return s.HoldState(ctx, holdID, voter)
}

// HoldState returns the results of a hold, the own vote of the voter and how many votes are
// left. A zero Voter means nobody: no own vote and all votes left.
func (s *Store) HoldState(ctx context.Context, holdID int64, voter Voter) (Response, error) {
	exists, err := catalogue.HasHold(ctx, s.pool, holdID)
	if err != nil {
		return Response{}, err
	}
	if !exists {
		return Response{}, ErrNotFound
	}
	all, err := VisibleResults(ctx, s.pool, holdID)
	if err != nil {
		return Response{}, err
	}
	results, ok := all[holdID]
	if !ok {
		results = CountVotes(nil, nil)
	}
	resp := Response{Results: results}
	if voter.IsAccount {
		resp.VotesLeft = nil // an account has no limit
	} else {
		left := maxVotesPerVisitor
		resp.VotesLeft = &left
	}
	if voter.ID == 0 {
		return resp, nil
	}
	mine, used, err := s.mine(ctx, holdID, voter)
	if err != nil {
		return Response{}, err
	}
	resp.Mine = mine
	if !voter.IsAccount {
		left := max(0, maxVotesPerVisitor-used)
		resp.VotesLeft = &left
	}
	return resp, nil
}

// VisibleResults counts the votes of one hold, or of all holds when holdID is 0, without the hidden answers. Imported
// votes count too. A hold without votes is not in the map.
func VisibleResults(ctx context.Context, q catalogue.Querier, holdID int64) (map[int64]Results, error) {
	hidden, err := HiddenAnswers(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT hold_id, manufacturer, model, type, size FROM vote WHERE $1 = 0 OR hold_id = $1`, holdID)
	if err != nil {
		return nil, err
	}
	votes := map[int64][]Values{}
	var id int64
	var v Values
	if _, err := pgx.ForEachRow(rows, []any{&id, &v.Manufacturer, &v.Model, &v.Type, &v.Size}, func() error {
		votes[id] = append(votes[id], v)
		return nil
	}); err != nil {
		return nil, err
	}
	all := make(map[int64]Results, len(votes))
	for id, values := range votes {
		results := CountVotes(values, hidden)
		for _, counts := range []*[]Count{&results.Manufacturer, &results.Model, &results.Type, &results.Size} {
			*counts = slices.DeleteFunc(*counts, func(c Count) bool { return c.Hidden })
		}
		all[id] = results
	}
	return all, nil
}

// CountVotes counts the votes for each of the four fields and marks the hidden answers.
func CountVotes(votes []Values, hidden Hidden) Results {
	var counters [4]counter
	for _, vote := range votes {
		for i, value := range vote.List() {
			counters[i].add(value)
		}
	}
	var counts [4][]Count
	for i, c := range counters {
		counts[i] = c.counts()
		for j := range counts[i] {
			counts[i][j].Hidden = hidden.Has(Fields[i], counts[i][j].Value)
		}
	}
	return Results{Manufacturer: counts[0], Model: counts[1], Type: counts[2], Size: counts[3]}
}

// Hidden holds the answers that nobody should see.
type Hidden map[hiddenAnswer]bool

type hiddenAnswer struct{ Field, Value string }

// Has reports whether an answer is hidden, in any spelling that is counted together with the hidden one.
func (h Hidden) Has(field, value string) bool {
	return h[hiddenAnswer{field, strings.ToLower(value)}]
}

// HiddenAnswers reads all hidden answers.
func HiddenAnswers(ctx context.Context, q catalogue.Querier) (Hidden, error) {
	rows, err := q.Query(ctx, `SELECT field, value FROM hidden_answer`)
	if err != nil {
		return nil, err
	}
	answers, err := pgx.CollectRows(rows, pgx.RowToStructByPos[hiddenAnswer])
	if err != nil {
		return nil, err
	}
	hidden := Hidden{}
	for _, answer := range answers {
		hidden[answer] = true
	}
	return hidden, nil
}

// mine returns the own vote of the voter on the hold and how many holds the voter voted on.
func (s *Store) mine(ctx context.Context, holdID int64, voter Voter) (*Values, int, error) {
	column := voter.column()
	mine := &Values{}
	err := s.pool.QueryRow(ctx, `SELECT manufacturer, model, type, size FROM vote
		WHERE hold_id = $1 AND `+column+` = $2`, holdID, voter.ID).
		Scan(&mine.Manufacturer, &mine.Model, &mine.Type, &mine.Size)
	if errors.Is(err, pgx.ErrNoRows) {
		mine = nil
	} else if err != nil {
		return nil, 0, err
	}
	var used int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM vote WHERE `+column+` = $1`, voter.ID).Scan(&used); err != nil {
		return nil, 0, err
	}
	return mine, used, nil
}

// votedHoldIDs returns the holds a voter voted on. The column is voter.column().
func votedHoldIDs(ctx context.Context, q catalogue.Querier, column string, id int64) (map[int64]bool, error) {
	rows, err := q.Query(ctx, `SELECT hold_id FROM vote WHERE `+column+` = $1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	held := map[int64]bool{}
	for rows.Next() {
		var holdID int64
		if err := rows.Scan(&holdID); err != nil {
			return nil, err
		}
		held[holdID] = true
	}
	return held, rows.Err()
}

// CleanValues trims the values and checks them: at most 100 characters, no control characters,
// a hold type that exists, and the known spelling of a manufacturer.
func CleanValues(ctx context.Context, q catalogue.Querier, values Values) (Values, error) {
	known, err := catalogue.KnownManufacturers(ctx, q)
	if err != nil {
		return Values{}, err
	}
	var out Values
	if out.Manufacturer, err = clean(values.Manufacturer); err != nil {
		return Values{}, err
	}
	if out.Model, err = clean(values.Model); err != nil {
		return Values{}, err
	}
	if out.Type, err = clean(values.Type); err != nil {
		return Values{}, err
	}
	if out.Size, err = clean(values.Size); err != nil {
		return Values{}, err
	}
	if out.Manufacturer != nil {
		if name, ok := known[strings.ToLower(*out.Manufacturer)]; ok {
			out.Manufacturer = &name
		}
	}
	if out.Type != nil {
		var exists bool
		if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM hold_type WHERE name = $1)`, *out.Type).Scan(&exists); err != nil {
			return Values{}, err
		}
		if !exists {
			return Values{}, ErrInvalid
		}
	}
	return out, nil
}

// clean trims a value. "" and "unknown" (ignoring case) mean no opinion.
func clean(s *string) (*string, error) {
	if s == nil {
		return nil, nil
	}
	v := strings.TrimSpace(*s)
	if v == "" || strings.EqualFold(v, "unknown") {
		return nil, nil
	}
	if utf8.RuneCountInString(v) > maxValueChars || strings.IndexFunc(v, unicode.IsControl) >= 0 {
		return nil, ErrInvalid
	}
	return &v, nil
}

// counter aggregates the values of one field, grouping spellings that differ only in case.
type counter struct {
	groups map[string]*group
}

type group struct {
	votes     int
	spellings map[string]int
}

func (c *counter) add(v *string) {
	if v == nil {
		return
	}
	if c.groups == nil {
		c.groups = map[string]*group{}
	}
	key := strings.ToLower(*v)
	g := c.groups[key]
	if g == nil {
		g = &group{spellings: map[string]int{}}
		c.groups[key] = g
	}
	g.votes++
	g.spellings[*v]++
}

// counts returns the values most votes first, then by name, each shown with its most used
// spelling. The result is never nil.
func (c *counter) counts() []Count {
	out := make([]Count, 0, len(c.groups))
	for _, g := range c.groups {
		best, bestN := "", -1
		for spelling, n := range g.spellings {
			if n > bestN || (n == bestN && spelling < best) {
				best, bestN = spelling, n
			}
		}
		out = append(out, Count{Value: best, Votes: g.votes})
	}
	slices.SortFunc(out, func(a, b Count) int {
		return cmp.Or(cmp.Compare(b.Votes, a.Votes), strings.Compare(a.Value, b.Value))
	})
	return out
}
