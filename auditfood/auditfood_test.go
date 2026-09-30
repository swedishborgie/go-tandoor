package auditfood

import (
	"testing"
)

func TestJaccardSimilarity(t *testing.T) {
	cases := []struct {
		a, b string
		want float64
	}{
		{"chicken", "chicken", 1.0},
		{"Diced Chicken", "Chicken", 0.5}, // {diced,chicken} vs {chicken}: inter 1, union 2
		{"chicken", "beef", 0.0},
		{"", "", 1.0},
		{"", "chicken", 0.0},
	}
	for _, tc := range cases {
		got := JaccardSimilarity(tc.a, tc.b)
		if got < tc.want-1e-9 || got > tc.want+1e-9 {
			t.Errorf("JaccardSimilarity(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestWordSet(t *testing.T) {
	set := WordSet("Diced CHICKEN")
	if len(set) != 2 {
		t.Fatalf("len(set) = %d, want 2", len(set))
	}
	for _, w := range []string{"diced", "chicken"} {
		if _, ok := set[w]; !ok {
			t.Errorf("missing %q in set", w)
		}
	}
}

func TestUnitIDFromRef(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want int
	}{
		{"nil", nil, 0},
		{"int", 17, 17},
		{"float64", float64(42), 42},
		{"object", map[string]any{"id": float64(7), "name": "gram"}, 7},
		{"object no id", map[string]any{"name": "gram"}, 0},
		{"string", "gram", 0},
	}
	for _, tc := range cases {
		if got := unitIDFromRef(tc.v); got != tc.want {
			t.Errorf("%s: unitIDFromRef = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestParseFoodPropertiesDictShape(t *testing.T) {
	// Tandoor returns food_properties as an object keyed by property type ID.
	v := map[string]any{
		"8": map[string]any{"name": "Calories", "total_value": 1377.0, "unit": "kcal", "food_values": map[string]any{"1030": map[string]any{"value": 1200.0}}},
		"5": map[string]any{"name": "Proteins", "total_value": nil},
	}
	typeNames := map[int]string{8: "Calories", 5: "Proteins"}
	rows := parseFoodProperties(v, typeNames, 4)
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	// rows sorted by key: 5 (Proteins) first
	if rows[0].TypeID != 5 || rows[0].Name != "Proteins" || !rows[0].MissingValue {
		t.Errorf("row 0 = %+v, want Proteins missing_value", rows[0])
	}
	if rows[1].TypeID != 8 || rows[1].Name != "Calories" || rows[1].TotalValue == nil || *rows[1].TotalValue != 1377.0 {
		t.Errorf("row 1 = %+v, want Calories 1377", rows[1])
	}
	if rows[1].PerServing == nil || *rows[1].PerServing != 344.25 {
		t.Errorf("per_serving = %v, want 344.25", rows[1].PerServing)
	}
}

func TestParseFoodPropertiesListShape(t *testing.T) {
	v := []any{
		map[string]any{"type": 8, "total_value": 400.0},
	}
	rows := parseFoodProperties(v, map[int]string{8: "Calories"}, 2)
	if len(rows) != 1 || rows[0].TypeID != 8 || rows[0].TotalValue == nil || *rows[0].TotalValue != 400.0 {
		t.Fatalf("got %+v", rows)
	}
	if rows[0].PerServing == nil || *rows[0].PerServing != 200.0 {
		t.Errorf("per_serving = %v, want 200", rows[0].PerServing)
	}
}

func TestParseFoodPropertiesNil(t *testing.T) {
	if rows := parseFoodProperties(nil, nil, 4); len(rows) != 0 {
		t.Fatalf("got %d rows, want 0", len(rows))
	}
	if rows := parseFoodProperties(map[string]any{}, nil, 4); len(rows) != 0 {
		t.Fatalf("empty map: got %d rows, want 0", len(rows))
	}
}
