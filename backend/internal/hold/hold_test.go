package hold

import (
	"encoding/json"
	"testing"

	"github.com/setrsoft/holds-dataset-hub/backend/internal/database"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/database/dbtest"
)

func TestRead(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	if _, err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO hold (id, metadata) VALUES
			(1, '{"id":1,"manufacturer":"Flathold","model":"Unknown","type":"jug","size":"","color_of_scan":"#7D8589","created_at":1753109121}'),
			(2, '{"id":2}'), (3, '{"id":3}'), (4, '{"id":4,"size":12,"labels":"broken"}');
		INSERT INTO hidden_answer (field, value) VALUES ('model', 'insult');
		INSERT INTO vote (hold_id, manufacturer, model, type, size, imported) VALUES
			(1, NULL, 'Insult', NULL, 'M', true),
			(2, 'Aix', 'Wave', NULL, NULL, true), (2, NULL, NULL, 'jug', 'L', true);
		INSERT INTO identification (hold_id, manufacturer) VALUES (3, 'ArtLine')`); err != nil {
		t.Fatal(err)
	}

	c, err := Read(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	const files = `https://huggingface.co/datasets/setrsoft/climbing-holds/resolve/main/`
	const none = `{"manufacturer":[],"model":[],"type":[],"size":[]}`
	want := []string{
		// The only answer for the model is hidden, so the model is still missing.
		`{"id":1,"hold_id":"0000000001","manufacturer":"Flathold","model":null,"type":"jug","size":null,"is_confirmed":false,` +
			`"needs_attention":true,"missing":["model"],` +
			`"votes":{"manufacturer":[],"model":[],"type":[],"size":[{"value":"M","votes":1}]},` +
			`"color_of_scan":"#7D8589","available_colors":[],"labels":[],"created_at":"2025-07-21T14:45:21Z","updated_at":null,` +
			`"files":{"glb":"` + files + `0000000001/hold.glb","texture":"` + files + `0000000001/texture.png",` +
			`"metadata":"` + files + `0000000001/metadata.json","preview_360":"` + files + `0000000001/360/7d8589.png"},` +
			`"page_url":"https://huggingface.co/datasets/setrsoft/climbing-holds/tree/main/0000000001"}`,
		// A vote for every field, from different people.
		`{"needs_attention":false,"missing":[],"votes":4}`,
		// Confirming a hold does not fill in what is still unknown.
		`{"needs_attention":true,"missing":["model","type","size"],"votes":0,"votes_json":` + none + `}`,
		// Wrong types in the dataset count as unknown.
		`{"needs_attention":true,"missing":["manufacturer","model","type","size"],"votes":0,"votes_json":` + none + `}`,
	}
	if len(c.Holds) != len(want) {
		t.Fatalf("got %d holds, want %d", len(c.Holds), len(want))
	}
	if got := toJSON(t, c.Holds[0]); got != want[0] {
		t.Errorf("hold 1:\n got %s\nwant %s", got, want[0])
	}
	for i, h := range c.Holds[1:] {
		got := map[string]any{"needs_attention": h.NeedsAttention, "missing": h.Missing, "votes": h.VoteCount()}
		if h.VoteCount() == 0 {
			got["votes_json"] = h.Votes
		}
		var wantValue any
		if err := json.Unmarshal([]byte(want[i+1]), &wantValue); err != nil {
			t.Fatal(err)
		}
		var gotValue any
		if err := json.Unmarshal([]byte(toJSON(t, got)), &gotValue); err != nil {
			t.Fatal(err)
		}
		if toJSON(t, gotValue) != toJSON(t, wantValue) {
			t.Errorf("hold %d:\n got %s\nwant %s", h.ID, toJSON(t, gotValue), toJSON(t, wantValue))
		}
	}
	if !c.Holds[2].IsConfirmed || c.Holds[1].IsConfirmed {
		t.Error("only hold 3 is confirmed")
	}
}

func toJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
