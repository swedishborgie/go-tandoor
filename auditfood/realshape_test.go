package auditfood

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	tandoor "github.com/swedishborgie/go-tandoor"
	"github.com/swedishborgie/go-tandoor/property"
	"github.com/swedishborgie/go-tandoor/unit"
)

// realFDCSearchFood returns a search-result food whose foodNutrients use the
// shape FDC actually sends: nested nutrient objects where `number` is a
// string and `id` is the numeric nutrient ID.
func realFDCSearchFood(fdcID int, dataType, description string, nutrients []map[string]any) map[string]any {
	return map[string]any{
		"fdcId":         fdcID,
		"dataType":      dataType,
		"description":   description,
		"score":         100.0,
		"foodNutrients": nutrients,
	}
}

// realNutrient builds one nested nutrient entry in the wire shape.
func realNutrient(id uint, number string, name string, amount float64) map[string]any {
	return map[string]any{
		"amount": amount,
		"nutrient": map[string]any{
			"id":       id,
			"number":   number,
			"name":     name,
			"unitName": "g",
		},
		"type": "FoodNutrient",
	}
}

// TestMacroGate_RealFDCSearchShape guards against the wire-shape mismatch:
// FDC search responses nest nutrient data under `nutrient` with a *string*
// `number`, while the gate previously keyed on a flat numeric `number`.
func TestMacroGate_RealFDCSearchShape(t *testing.T) {
	nutrients := []map[string]any{
		realNutrient(1008, "208", "Energy (Atwater General Factors)", 158.0),
		realNutrient(1003, "203", "Protein", 5.8),
		realNutrient(1004, "204", "Total lipid (fat)", 1.0),
		realNutrient(1005, "205", "Carbohydrate, by difference", 30.9),
	}
	search := realFDCSearchFood(1001, "SR Legacy", "PASTA, spaghetti, cooked", nutrients)

	fdcClient := newFakeFDC(t, []map[string]any{search})
	status, candidates, err := candidateMode(context.Background(), fdcClient, "pasta", 8)
	require.NoError(t, err)
	require.Equal(t, "candidates", status)
	require.Len(t, candidates, 1)
	assert.True(t, candidates[0].MacroOK, "gate must pass for a food with all 4 macros in the real wire shape")
	assert.InDelta(t, 158.0, candidates[0].Macros["calories"], 1e-9)
	assert.InDelta(t, 30.9, candidates[0].Macros["carbohydrates"], 1e-9)
}

// TestMacroGate_DCFFaultSearchShape covers FDC search results with no
// format param, which use camelCase keys: nutrientId (numeric),
// nutrientNumber (string NDB code), and value (instead of amount).
func TestMacroGate_DCFFaultSearchShape(t *testing.T) {
	search := map[string]any{
		"fdcId":       2705386,
		"dataType":    "Survey (FNDDS)",
		"description": "Milk, reduced fat (2%)",
		"score":       100.0,
		"foodNutrients": []map[string]any{
			{"nutrientId": 1008, "nutrientNumber": "208", "nutrientName": "Energy (Atwater General Factors)", "unitName": "KCAL", "value": 50.0},
			{"nutrientId": 1003, "nutrientNumber": "203", "nutrientName": "Protein", "unitName": "G", "value": 3.36},
			{"nutrientId": 1004, "nutrientNumber": "204", "nutrientName": "Total lipid (fat)", "unitName": "G", "value": 1.9},
			{"nutrientId": 1005, "nutrientNumber": "205", "nutrientName": "Carbohydrate, by difference", "unitName": "G", "value": 4.8},
		},
	}

	fdcClient := newFakeFDC(t, []map[string]any{search})
	_, candidates, err := candidateMode(context.Background(), fdcClient, "milk", 8)
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	assert.True(t, candidates[0].MacroOK, "gate must pass for the camelCase default-format shape")
	assert.InDelta(t, 50.0, candidates[0].Macros["calories"], 1e-9)
	assert.InDelta(t, 3.36, candidates[0].Macros["protein"], 1e-9)
}

// TestMacroGate_RealShape_ZeroAmountStillFails keeps the gate strict: a
// nested-shape nutrient with a zero amount must fail the 4-macro check.
func TestMacroGate_RealShape_ZeroAmountStillFails(t *testing.T) {
	nutrients := []map[string]any{
		realNutrient(1008, "208", "Energy", 0.0),
		realNutrient(1003, "203", "Protein", 5.8),
		realNutrient(1004, "204", "Fat", 1.0),
		realNutrient(1005, "205", "Carbs", 30.9),
	}
	search := realFDCSearchFood(1002, "Branded", "BAD FOOD", nutrients)

	fdcClient := newFakeFDC(t, []map[string]any{search})
	_, candidates, err := candidateMode(context.Background(), fdcClient, "bad", 8)
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	assert.False(t, candidates[0].MacroOK, "zero energy must fail the gate")
}

// TestPrepare_ExistingFoodFDCAppliedAgainstRealAPI exercises Prepare's
// override path against a Tandoor fake that honors real API behavior:
// PATCH /api/food/{id}/ applies only fields present in the body (a later
// property PATCH without fdc_id must not clobber it), and bodies carrying
// read-only fields are rejected with 400. This guards the live-instance bug
// where the override PATCH sent a full Food object — with id/full_name —
// whose fdc_id never persisted, leaving the food macro-less.
func TestPrepare_ExistingFoodFDCAppliedAgainstRealAPI(t *testing.T) {
	f := newFakeTandoor()
	f.units = []unit.Unit{gramUnit(7)}
	f.propTypes = []property.Type{
		{ID: 8, Name: "Calories", Unit: "kcal", FDCID: iPtr(1008)},
		{ID: 5, Name: "Proteins", Unit: "g", FDCID: iPtr(1003)},
	}
	f.addFood("Milk")
	f.mu.Lock()
	f.foods[0].FDCID = iPtr(111)
	f.mu.Unlock()

	// Strict fake: reject PATCH bodies that carry non-writable fields, the
	// way Tandoor's food PATCH does. Record bodies for diagnostics.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/api/food/") {
			var raw map[string]any
			if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
				t.Errorf("decode patch body: %v", err)
			}
			for _, ro := range []string{"name", "full_name", "description", "shopping"} {
				if _, ok := raw[ro]; ok {
					w.WriteHeader(http.StatusBadRequest)
					writeJSON(w, map[string]any{"detail": fmt.Sprintf("%s is not writable", ro)})
					return
				}
			}
			// Mirror Tandoor's partial-update semantics: only fields present
			// in the body are applied; a later PATCH without fdc_id must not
			// clobber it.
			if v, ok := raw["fdc_id"]; ok {
				f.mu.Lock()
				if n, ok := v.(float64); ok && len(f.foods) > 0 && f.foods[0].ID == 1 {
					fid := int(n)
					f.foods[0].FDCID = &fid
				}
				f.mu.Unlock()
			}
		}
		f.handler()(w, r)
	}))
	t.Cleanup(server.Close)

	c, err := tandoor.NewClient(server.URL)
	require.NoError(t, err)
	fdcClient := newFakeFDC(t, nil)

	_, err = Prepare(context.Background(), c, fdcClient, &PrepareOptions{
		Name:  "Milk",
		FDCID: iPtr(222),
	})
	// The call must succeed and the food's FDC ID must actually change.
	require.NoError(t, err)

	stored, err := c.Foods().Get(context.Background(), 1)
	require.NoError(t, err)
	require.NotNil(t, stored.FDCID, "fdc_id override must persist on the existing food")
	assert.Equal(t, 222, *stored.FDCID, "food must carry the override FDC ID, not the old one")
}
