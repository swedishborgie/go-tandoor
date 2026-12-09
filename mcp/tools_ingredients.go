package mcp

import (
	"context"
	"errors"
	"fmt"

	mcpgo "github.com/mark3labs/mcp-go/mcp"

	"github.com/swedishborgie/go-tandoor/ingredient"
	"github.com/swedishborgie/go-tandoor/pagination"
)

func registerIngredientTools(d *deps) []toolDef {
	listOpts := []mcpgo.ToolOption{mcpgo.WithDescription("List ingredients. Filters: food_id only (recipe_id and space_id are ignored by the API and rejected). For a recipe's ingredients use step_recipe_get; for a food's usage use food_inspect. Use all=true for the full set; jq projects fields to keep output small.")}
	listOpts = append(listOpts, baselineListParams()...)
	listOpts = append(listOpts,
		mcpgo.WithInteger("food_id", mcpgo.Description("Filter by food ID (the only working server-side filter)")),
		mcpgo.WithInteger("recipe_id", mcpgo.Description("Rejected: the API ignores the recipe filter. Use step_recipe_get instead.")),
		mcpgo.WithInteger("space_id", mcpgo.Description("Rejected: the API ignores the space filter. Use space_list or ingredient_list without it.")),
	)
	list := mcpgo.NewTool("ingredient_list", listOpts...)
	listHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		// The API silently ignores recipe/space filters on /api/ingredient/;
		// returning them unfiltered is a footgun, so reject them loudly.
		for _, key := range []string{"recipe_id", "space_id"} {
			if _, ok := req.GetArguments()[key]; ok {
				return errResult(fmt.Errorf("ingredient_list does not support %s: the Tandoor API ignores that filter. For a recipe's ingredients use step_recipe_get.", key)), nil
			}
		}
		opts := &ingredient.ListOptions{
			ListOptions: baseListOptions(req, d),
			FoodID:      req.GetInt("food_id", 0),
		}
		first, err := d.Tandoor.Ingredients().List(ctx, opts)
		if err != nil {
			return errResult(err), nil
		}
		return listAllResult(ctx, req, first, func(page int) (*pagination.Paginated[ingredient.Ingredient], error) {
			o2 := *opts
			o2.Page = page
			return d.Tandoor.Ingredients().List(ctx, &o2)
		})
	}

	get := mcpgo.NewTool("ingredient_get",
		mcpgo.WithDescription("Get a single ingredient by ID (includes its food, unit, and amount)."),
		mcpgo.WithInteger("id", mcpgo.Required(), mcpgo.Description("Ingredient ID")),
		jqParam(),
	)
	getHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		id, err := req.RequireInt("id")
		if err != nil {
			return errResult(err), nil
		}
		res, err := d.Tandoor.Ingredients().Get(ctx, id)
		if err != nil {
			return errResult(err), nil
		}
		return jsonResultJQ(ctx, req, res)
	}

	// --- writes ---
	ingredientWriteFields := []mcpgo.ToolOption{
		mcpgo.WithInteger("food_id", mcpgo.Description("Food ID (0 for header-only ingredients)")),
		mcpgo.WithInteger("unit_id", mcpgo.Description("Unit ID (0 for none)")),
		mcpgo.WithNumber("amount", mcpgo.Description("Amount (default 0)")),
		mcpgo.WithString("note", mcpgo.Description("Note (e.g. chopped, optional)")),
		mcpgo.WithInteger("order", mcpgo.Description("Order within the step")),
		mcpgo.WithBoolean("is_header", mcpgo.Description("Mark as a section header")),
		mcpgo.WithBoolean("no_amount", mcpgo.Description("Ingredient has no amount (e.g. pinch)")),
		mcpgo.WithString("original_text", mcpgo.Description("Original ingredient text (for imports)")),
	}
	// buildIngredient constructs an ingredient write payload. full is true
	// for create/update, where the API requires the food, unit, and amount
	// keys (null food/unit = no food/unit; amount defaults to 0). For patch
	// the keys are omitted unless provided.
	buildIngredient := func(id int, req mcpgo.CallToolRequest, full bool) (*ingredient.Ingredient, error) {
		i := &ingredient.Ingredient{ID: id, ForceRefs: full}
		if v, err := req.RequireInt("food_id"); err == nil && v != 0 {
			i.FoodID = v
		}
		if v, err := req.RequireInt("unit_id"); err == nil && v != 0 {
			i.UnitID = v
		}
		if v, err := req.RequireFloat("amount"); err == nil || full {
			i.Amount = &v
		}
		if v, err := req.RequireString("note"); err == nil {
			i.Note = v
		}
		if v, err := req.RequireInt("order"); err == nil {
			i.Order = v
		}
		if v, err := req.RequireBool("is_header"); err == nil {
			i.IsHeader = v
		}
		if v, err := req.RequireBool("no_amount"); err == nil {
			i.NoAmount = v
		}
		if v, err := req.RequireString("original_text"); err == nil {
			i.OriginalText = v
		}
		return i, nil
	}

	// ingredient_create is rejected without writing: Tandoor's Ingredient
	// serializer has no `step` field, so POST /api/ingredient/ can only
	// create standalone (step=NULL) rows. Those rows are invisible to every
	// ingredient API action (list/retrieve/patch/delete are filtered to
	// ingredients reachable through a recipe step) and can never be deleted
	// through the API. The write fields stay declared so calls shaped like
	// the old tool still reach the handler and get the explanatory error
	// instead of a schema complaint.
	standaloneErr := errors.New("ingredient_create is unsupported: Tandoor's API cannot create step-linked ingredients (the endpoint has no step field), so an ingredient created this way is a standalone row that no API endpoint can see or delete. Add the ingredient to a recipe instead: recipe_add_ingredients (append to a step), step_update (send the step's full ingredients list), or recipe_update (full steps payload with complete ingredient objects)")
	ingCreateOpts := append([]mcpgo.ToolOption{
		mcpgo.WithDescription("Unsupported — always returns an error: Tandoor's API cannot create step-linked ingredients, so this would create a standalone row that is invisible and undeletable via the API. Use recipe_add_ingredients, step_update, or recipe_update to add ingredients to a recipe's steps."),
	}, ingredientWriteFields...)
	ingCreate := mcpgo.NewTool("ingredient_create", ingCreateOpts...)
	ingCreateHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		return errResult(standaloneErr), nil
	}

	ingUpdateOpts := append([]mcpgo.ToolOption{
		mcpgo.WithDescription("Update an ingredient (full replacement). Returns the updated ingredient."),
		mcpgo.WithInteger("id", mcpgo.Required(), mcpgo.Description("Ingredient ID")),
	}, ingredientWriteFields...)
	ingUpdate := mcpgo.NewTool("ingredient_update", ingUpdateOpts...)
	ingUpdateHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		id, err := req.RequireInt("id")
		if err != nil {
			return errResult(err), nil
		}
		i, err := buildIngredient(id, req, true)
		if err != nil {
			return errResult(err), nil
		}
		return runWrite(func() (any, error) {
			return d.Tandoor.Ingredients().Update(ctx, i)
		})
	}

	ingPatchOpts := append([]mcpgo.ToolOption{
		mcpgo.WithDescription("Partially update an ingredient. Only provided fields change."),
		mcpgo.WithInteger("id", mcpgo.Required(), mcpgo.Description("Ingredient ID")),
	}, ingredientWriteFields...)
	ingPatch := mcpgo.NewTool("ingredient_patch", ingPatchOpts...)
	ingPatchHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		id, err := req.RequireInt("id")
		if err != nil {
			return errResult(err), nil
		}
		i, err := buildIngredient(id, req, false)
		if err != nil {
			return errResult(err), nil
		}
		return runWrite(func() (any, error) {
			return d.Tandoor.Ingredients().Patch(ctx, i)
		})
	}

	ingDelete := mcpgo.NewTool("ingredient_delete",
		mcpgo.WithDescription("Delete an ingredient. Fails if it is still in use."),
		mcpgo.WithInteger("id", mcpgo.Required(), mcpgo.Description("Ingredient ID")),
	)
	ingDeleteHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		id, err := req.RequireInt("id")
		if err != nil {
			return errResult(err), nil
		}
		return deleteResult(fmt.Sprintf("api/ingredient/%d/", id), func() error {
			return d.Tandoor.Ingredients().Delete(ctx, id)
		})
	}

	return []toolDef{
		{tool: list, handler: listHandler},
		{tool: get, handler: getHandler},
		{tool: ingCreate, handler: ingCreateHandler, write: true},
		{tool: ingUpdate, handler: ingUpdateHandler, write: true},
		{tool: ingPatch, handler: ingPatchHandler, write: true},
		{tool: ingDelete, handler: ingDeleteHandler, write: true},
	}
}
