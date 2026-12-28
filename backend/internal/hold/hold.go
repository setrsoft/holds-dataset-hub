// Package hold puts together everything the website and the public API show about a hold: its values, the votes, what
// is still missing, and where its files are.
package hold

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/setrsoft/holds-dataset-hub/backend/internal/catalogue"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/vote"
)

const datasetURL = "https://huggingface.co/datasets/setrsoft/climbing-holds"

// Hold is one hold as the public API returns it. Other people's programs read it: fields can be added, but not
// renamed or removed.
type Hold struct {
	ID     int64  `json:"id"`
	HoldID string `json:"hold_id"` // its folder in the dataset
	// Values are the confirmed ones, or else those of the dataset. nil means unknown.
	vote.Values
	IsConfirmed bool `json:"is_confirmed"`
	// NeedsAttention is true while Missing has an entry.
	NeedsAttention bool `json:"needs_attention"`
	// Missing are the fields with neither a value nor a vote.
	Missing []string `json:"missing"`
	// Votes leaves out hidden answers.
	Votes           vote.Results `json:"votes"`
	ColorOfScan     *string      `json:"color_of_scan"`
	AvailableColors []string     `json:"available_colors"`
	Labels          []string     `json:"labels"`
	CreatedAt       *time.Time   `json:"created_at"`
	UpdatedAt       *time.Time   `json:"updated_at"`
	Files           Files        `json:"files"`
	PageURL         string       `json:"page_url"`
}

// Files are the addresses of the files on Hugging Face.
type Files struct {
	GLB      string `json:"glb"`
	Texture  string `json:"texture"`
	Metadata string `json:"metadata"`
	// Preview360 is an image with the hold from all sides. nil when the color in its name is not known.
	Preview360 *string `json:"preview_360"`
}

// VoteCount is the number of answers of all four fields.
func (h Hold) VoteCount() int {
	count := 0
	for _, answers := range h.Votes.List() {
		for _, answer := range answers {
			count += answer.Votes
		}
	}
	return count
}

// Catalogue is every hold of the dataset, ordered by ID, with the known brands and types.
type Catalogue struct {
	Holds         []Hold
	Manufacturers []string
	Types         []string
}

// Read returns the holds of the newest sync.
func Read(ctx context.Context, pool *pgxpool.Pool) (Catalogue, error) {
	metadata, manufacturers, types, err := catalogue.Read(ctx, pool)
	if err != nil {
		return Catalogue{}, err
	}
	votes, err := vote.VisibleResults(ctx, pool, 0)
	if err != nil {
		return Catalogue{}, err
	}
	rows, err := pool.Query(ctx, `SELECT hold_id FROM identification`)
	if err != nil {
		return Catalogue{}, err
	}
	confirmedIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return Catalogue{}, err
	}
	confirmed := map[int64]bool{}
	for _, id := range confirmedIDs {
		confirmed[id] = true
	}

	holds := make([]Hold, 0, len(metadata))
	for _, raw := range metadata {
		h, err := parse(raw)
		if err != nil {
			return Catalogue{}, err
		}
		h.IsConfirmed = confirmed[h.ID]
		results, ok := votes[h.ID]
		if !ok {
			results = vote.CountVotes(nil, nil)
		}
		h.setVotes(results)
		holds = append(holds, h)
	}
	return Catalogue{Holds: holds, Manufacturers: manufacturers, Types: types}, nil
}

func (h *Hold) setVotes(results vote.Results) {
	h.Votes = results
	h.Missing = []string{}
	answers := results.List()
	for i, value := range h.List() {
		if value == nil && len(answers[i]) == 0 {
			h.Missing = append(h.Missing, vote.Fields[i])
		}
	}
	h.NeedsAttention = len(h.Missing) > 0
}

func parse(raw json.RawMessage) (Hold, error) {
	var m struct {
		ID int64 `json:"id"`
		vote.Values
		ColorOfScan     *string  `json:"color_of_scan"`
		AvailableColors []string `json:"available_colors"`
		Labels          []string `json:"labels"`
		CreatedAt       int64    `json:"created_at"`
		LastUpdate      int64    `json:"last_update"`
	}
	// A field of the wrong type stays empty. One such mistake in the dataset must not take down the whole catalogue.
	var wrongType *json.UnmarshalTypeError
	if err := json.Unmarshal(raw, &m); err != nil && !errors.As(err, &wrongType) {
		return Hold{}, fmt.Errorf("read the metadata of a hold: %w", err)
	}

	folder := fmt.Sprintf("%010d", m.ID)
	files := datasetURL + "/resolve/main/" + folder
	h := Hold{
		ID:     m.ID,
		HoldID: folder,
		Values: vote.Values{
			Manufacturer: catalogue.Known(m.Manufacturer), Model: catalogue.Known(m.Model),
			Type: catalogue.Known(m.Type), Size: catalogue.Known(m.Size),
		},
		ColorOfScan:     m.ColorOfScan,
		AvailableColors: append([]string{}, m.AvailableColors...), // [] and not null in JSON
		Labels:          append([]string{}, m.Labels...),
		CreatedAt:       unixTime(m.CreatedAt),
		UpdatedAt:       unixTime(m.LastUpdate),
		Files: Files{
			GLB:      files + "/hold.glb",
			Texture:  files + "/texture.png",
			Metadata: files + "/metadata.json",
		},
		PageURL: datasetURL + "/tree/main/" + folder,
	}
	if m.ColorOfScan != nil {
		if color := strings.TrimPrefix(strings.ToLower(*m.ColorOfScan), "#"); hexColor.MatchString(color) {
			preview := files + "/360/" + color + ".png"
			h.Files.Preview360 = &preview
		}
	}
	return h, nil
}

var hexColor = regexp.MustCompile(`^[0-9a-f]{6}$`)

func unixTime(seconds int64) *time.Time {
	if seconds <= 0 {
		return nil
	}
	t := time.Unix(seconds, 0).UTC()
	return &t
}
