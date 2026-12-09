package step

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/swedishborgie/go-tandoor/ingredient"
)

// Full is a step with its ingredients as full objects. The Step model
// reduces ingredients to IDs on unmarshal (for write payloads), and the
// Ingredient model marshals food/unit back down to IDs, so reads that need
// the ingredient details use these read-only shapes instead.
type Full struct {
	ID                   int              `json:"id,omitempty"`
	Name                 string           `json:"name,omitempty"`
	Instruction          string           `json:"instruction,omitempty"`
	Ingredients          []FullIngredient `json:"ingredients,omitempty"`
	Time                 int              `json:"time,omitempty"`
	Order                int              `json:"order,omitempty"`
	ShowAsHeader         bool             `json:"show_as_header,omitempty"`
	ShowIngredientsTable bool             `json:"show_ingredients_table,omitempty"`
}

// FullIngredient is an ingredient read shape that keeps the full food and
// unit objects the API returns (ingredient.Ingredient marshals them back
// to IDs, which loses the names).
type FullIngredient struct {
	ID       int              `json:"id,omitempty"`
	Food     *ingredient.Food `json:"food,omitempty"`
	Unit     *ingredient.Unit `json:"unit,omitempty"`
	Amount   *float64         `json:"amount,omitempty"`
	Note     string           `json:"note,omitempty"`
	Order    int              `json:"order,omitempty"`
	IsHeader bool             `json:"is_header,omitempty"`
	NoAmount bool             `json:"no_amount,omitempty"`
}

// fullStep parses a step payload from the API, keeping full ingredient
// objects (unlike Step, which reduces them to IDs).
func fullStep(data []byte) (Full, error) {
	var f Full
	if err := json.Unmarshal(data, &f); err != nil {
		return f, err
	}
	return f, nil
}

// WithIngredientsForRecipe returns every step of a recipe with its
// ingredients as full objects.
//
// Tandoor's step list endpoint returns ingredient IDs only, and its recipe
// filter on /api/ingredient/ is silently ignored, so this composes two
// working endpoints: GET /api/step/?recipe={id} for the step list and
// GET /api/step/{id}/ for each step's full ingredient set.
func (s *Service) WithIngredientsForRecipe(ctx context.Context, recipeID int) ([]Full, error) {
	page, err := s.List(ctx, &ListOptions{RecipeID: recipeID})
	if err != nil {
		return nil, fmt.Errorf("list steps for recipe %d: %w", recipeID, err)
	}
	out := make([]Full, 0, len(page.Results))
	for _, st := range page.Results {
		f, err := s.GetFull(ctx, st.ID)
		if err != nil {
			return nil, fmt.Errorf("get step %d: %w", st.ID, err)
		}
		out = append(out, f)
	}
	return out, nil
}

// GetFull retrieves a step by ID, keeping full ingredient objects.
func (s *Service) GetFull(ctx context.Context, id int) (Full, error) {
	var raw json.RawMessage
	if err := s.exec.DoJSON(ctx, "GET", fmt.Sprintf("api/step/%d/", id), nil, &raw); err != nil {
		return Full{}, err
	}
	return fullStep(raw)
}
