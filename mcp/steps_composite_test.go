package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/client"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tandoor "github.com/swedishborgie/go-tandoor"
)

// stepFake mimics the Tandoor API's step behavior, including the two
// quirks these tools work around:
//   - GET /api/step/?recipe={id} filters correctly but returns steps with
//     no ingredients embedded.
//   - GET /api/step/{id}/ returns the step with full ingredient objects.
type stepFake struct {
	steps []map[string]any // each has id, recipe, ingredients []map
}

func (f *stepFake) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/step/" {
			recipe := r.URL.Query().Get("recipe")
			out := []map[string]any{}
			for _, s := range f.steps {
				if recipe != "" && idStr(s["recipe"]) != recipe {
					continue
				}
				// List shape: ingredient IDs only (no embedded objects).
				ids := []int{}
				for _, ing := range ingredientsOf(s) {
					ids = append(ids, int(ing["id"].(float64)))
				}
				clone := map[string]any{"id": s["id"], "instruction": s["instruction"], "ingredients": ids}
				out = append(out, clone)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"count": len(out), "next": nil, "results": out})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/step/") {
			id := strings.Trim(r.URL.Path, "/")
			id = id[strings.LastIndex(id, "/")+1:]
			for _, s := range f.steps {
				if idStr(s["id"]) == id {
					_ = json.NewEncoder(w).Encode(s) // full shape with ingredient objects
					return
				}
			}
		}
		http.Error(w, `{"detail": "not found"}`, http.StatusNotFound)
	}
}

func idStr(v any) string {
	if n, ok := v.(float64); ok {
		return strconv.Itoa(int(n))
	}
	return ""
}

func ingredientsOf(s map[string]any) []map[string]any {
	raw, _ := s["ingredients"].([]any)
	out := []map[string]any{}
	for _, v := range raw {
		if m, ok := v.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func newStepFakeClient(t *testing.T, fake *stepFake) *client.Client {
	t.Helper()
	srv := httptest.NewServer(fake.handler())
	t.Cleanup(srv.Close)
	c, err := tandoor.NewClient(srv.URL)
	require.NoError(t, err)
	s := NewServer(c, nil)
	mc, err := client.NewInProcessClient(s)
	require.NoError(t, err)
	ctx := context.Background()
	require.NoError(t, mc.Start(ctx))
	initReq := mcpgo.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcpgo.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcpgo.Implementation{Name: "tandoor-mcp-test", Version: "0.0.0"}
	_, err = mc.Initialize(ctx, initReq)
	require.NoError(t, err)
	return mc
}

func stepFixture() *stepFake {
	return &stepFake{steps: []map[string]any{
		{
			"id": 994.0, "recipe": 161.0, "instruction": "Mix",
			"ingredients": []any{
				map[string]any{"id": 1721.0, "food": map[string]any{"id": 787.0, "name": "Eggs"}, "amount": 2.0},
			},
		},
		{
			"id": 995.0, "recipe": 161.0, "instruction": "Bake",
			"ingredients": []any{},
		},
	}}
}

// TestStepRecipeGet_AttachesIngredients verifies the composite: the step
// list returns IDs only, and the tool re-fetches each step so callers see
// full ingredient objects.
func TestStepRecipeGet_AttachesIngredients(t *testing.T) {
	c := newStepFakeClient(t, stepFixture())
	res := callTool(t, c, "step_recipe_get", map[string]any{"recipe_id": 161})
	require.False(t, res.IsError, resultText(t, res))

	var out []map[string]any
	require.NoError(t, json.Unmarshal([]byte(resultText(t, res)), &out))
	require.Len(t, out, 2)

	first := out[0]
	ings, ok := first["ingredients"].([]any)
	require.True(t, ok, "ingredients must be attached, got %T", first["ingredients"])
	require.Len(t, ings, 1)
	ing := ings[0].(map[string]any)
	food, _ := ing["food"].(map[string]any)
	require.NotNil(t, food, "ingredient must carry the full food object, got %v", ing)
	assert.EqualValues(t, 787, food["id"])
	assert.Equal(t, "Eggs", food["name"])
}

// TestStepList_RejectsRecipeID verifies the footgun guard: the API ignores
// the recipe filter, so the tool must error instead of returning everything.
func TestStepList_RejectsRecipeID(t *testing.T) {
	c := newStepFakeClient(t, stepFixture())
	res := callTool(t, c, "step_list", map[string]any{"recipe_id": 161})
	require.True(t, res.IsError)
	assert.Contains(t, resultText(t, res), "step_recipe_get")
}

// TestIngredientList_RejectsRecipeAndSpace verifies the same guard for
// ingredient_list's ignored filters.
func TestIngredientList_RejectsRecipeAndSpace(t *testing.T) {
	c := newStepFakeClient(t, stepFixture())
	res := callTool(t, c, "ingredient_list", map[string]any{"recipe_id": 161})
	require.True(t, res.IsError)
	assert.Contains(t, resultText(t, res), "step_recipe_get")

	res = callTool(t, c, "ingredient_list", map[string]any{"space_id": 3})
	require.True(t, res.IsError)
}
