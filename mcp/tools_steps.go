package mcp

import (
	"context"
	"fmt"

	mcpgo "github.com/mark3labs/mcp-go/mcp"

	"github.com/swedishborgie/go-tandoor/pagination"
	"github.com/swedishborgie/go-tandoor/step"
)

func registerStepTools(d *deps) []toolDef {
	listOpts := []mcpgo.ToolOption{mcpgo.WithDescription("List steps. Steps are NOT filtered by recipe_id (the API ignores that filter) — use step_recipe_get for a recipe's steps with ingredients. Use all=true for the full set; jq projects fields to keep output small.")}
	listOpts = append(listOpts, baselineListParams()...)
	listOpts = append(listOpts,
		mcpgo.WithInteger("recipe_id", mcpgo.Description("Rejected: the API ignores the recipe filter on the step list endpoint. Use step_recipe_get instead.")),
	)
	list := mcpgo.NewTool("step_list", listOpts...)
	listHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		if _, ok := req.GetArguments()["recipe_id"]; ok {
			return errResult(fmt.Errorf("step_list does not filter by recipe: the Tandoor API ignores the recipe filter. Use step_recipe_get instead.")), nil
		}
		opts := &step.ListOptions{
			ListOptions: baseListOptions(req, d),
		}
		first, err := d.Tandoor.Steps().List(ctx, opts)
		if err != nil {
			return errResult(err), nil
		}
		return listAllResult(ctx, req, first, func(page int) (*pagination.Paginated[step.Step], error) {
			o2 := *opts
			o2.Page = page
			return d.Tandoor.Steps().List(ctx, &o2)
		})
	}

	get := mcpgo.NewTool("step_get",
		mcpgo.WithDescription("Get a single step by ID (includes its ingredients as full objects)."),
		mcpgo.WithInteger("id", mcpgo.Required(), mcpgo.Description("Step ID")),
		jqParam(),
	)
	getHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		id, err := req.RequireInt("id")
		if err != nil {
			return errResult(err), nil
		}
		res, err := d.Tandoor.Steps().Get(ctx, id)
		if err != nil {
			return errResult(err), nil
		}
		return jsonResultJQ(ctx, req, res)
	}

	// step_recipe_get composes the step list and per-step endpoints: Tandoor's
	// step list endpoint ignores recipe filters and never embeds ingredients,
	// so this fetches each step by ID to get its full ingredient set.
	recipeGetOpts := []mcpgo.ToolOption{
		mcpgo.WithDescription("Get all steps of a recipe with their ingredients attached (the step list endpoint omits ingredients, so this composes the per-step endpoint). Use jq to project fields to keep output small."),
		mcpgo.WithInteger("recipe_id", mcpgo.Required(), mcpgo.Description("Recipe ID")),
		jqParam(),
	}
	recipeGet := mcpgo.NewTool("step_recipe_get", recipeGetOpts...)
	recipeGetHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		recipeID, err := req.RequireInt("recipe_id")
		if err != nil {
			return errResult(err), nil
		}
		steps, err := d.Tandoor.Steps().WithIngredientsForRecipe(ctx, recipeID)
		if err != nil {
			return errResult(err), nil
		}
		return jsonResultJQ(ctx, req, steps)
	}

	// --- writes ---
	stepWriteFields := []mcpgo.ToolOption{
		mcpgo.WithString("name", mcpgo.Description("Step name (optional, for titled steps)")),
		mcpgo.WithString("instruction", mcpgo.Description("Step instruction text")),
		mcpgo.WithInteger("time", mcpgo.Description("Step time in minutes")),
		mcpgo.WithInteger("order", mcpgo.Description("Order within the recipe")),
		mcpgo.WithBoolean("show_as_header", mcpgo.Description("Render the step name as a header")),
		mcpgo.WithArray("ingredient_ids", mcpgo.WithIntegerItems(), mcpgo.Description("IDs of ingredients attached to the step (replaces the current set)")),
	}
	// buildStep constructs a step write payload. requireIngredients is true
	// for create/update, where the API mandates the ingredients key (empty
	// list = no ingredients); false for patch, where nil omits the key.
	buildStep := func(id int, req mcpgo.CallToolRequest, requireIngredients bool) (*step.Step, error) {
		s := &step.Step{ID: id}
		if v, err := req.RequireString("name"); err == nil {
			s.Name = v
		}
		if v, err := req.RequireString("instruction"); err == nil {
			s.Instruction = v
		}
		if v, err := req.RequireInt("time"); err == nil {
			s.Time = v
		}
		if v, err := req.RequireInt("order"); err == nil {
			s.Order = v
		}
		if v, err := req.RequireBool("show_as_header"); err == nil {
			s.ShowAsHeader = v
		}
		if ids := req.GetIntSlice("ingredient_ids", nil); len(ids) > 0 {
			s.Ingredients = ids
		}
		if requireIngredients && s.Ingredients == nil {
			s.Ingredients = []int{}
		}
		return s, nil
	}

	stCreate := mcpgo.NewTool("step_create",
		mcpgo.WithDescription("Create a standalone step. Note: the API only shows steps attached to a visible recipe, so use step_update/patch/delete on steps created inside a recipe (via recipe_create/update). Returns the created step."),
		mcpgo.WithString("instruction", mcpgo.Description("Step instruction text")),
		mcpgo.WithString("name", mcpgo.Description("Step name (optional)")),
		mcpgo.WithInteger("time", mcpgo.Description("Step time in minutes")),
		mcpgo.WithInteger("order", mcpgo.Description("Order within the recipe")),
		mcpgo.WithBoolean("show_as_header", mcpgo.Description("Render the step name as a header")),
	)
	stCreateHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		s, err := buildStep(0, req, true)
		if err != nil {
			return errResult(err), nil
		}
		return runWrite(func() (any, error) {
			return d.Tandoor.Steps().Create(ctx, s)
		})
	}

	stUpdateOpts := append([]mcpgo.ToolOption{
		mcpgo.WithDescription("Update a step (full replacement). Returns the updated step."),
		mcpgo.WithInteger("id", mcpgo.Required(), mcpgo.Description("Step ID")),
	}, stepWriteFields...)
	stUpdate := mcpgo.NewTool("step_update", stUpdateOpts...)
	stUpdateHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		id, err := req.RequireInt("id")
		if err != nil {
			return errResult(err), nil
		}
		s, err := buildStep(id, req, true)
		if err != nil {
			return errResult(err), nil
		}
		return runWrite(func() (any, error) {
			return d.Tandoor.Steps().Update(ctx, s)
		})
	}

	stPatchOpts := append([]mcpgo.ToolOption{
		mcpgo.WithDescription("Partially update a step. Only provided fields change."),
		mcpgo.WithInteger("id", mcpgo.Required(), mcpgo.Description("Step ID")),
	}, stepWriteFields...)
	stPatch := mcpgo.NewTool("step_patch", stPatchOpts...)
	stPatchHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		id, err := req.RequireInt("id")
		if err != nil {
			return errResult(err), nil
		}
		s, err := buildStep(id, req, false)
		if err != nil {
			return errResult(err), nil
		}
		return runWrite(func() (any, error) {
			return d.Tandoor.Steps().Patch(ctx, s)
		})
	}

	stDelete := mcpgo.NewTool("step_delete",
		mcpgo.WithDescription("Delete a step (removes it from its recipe)."),
		mcpgo.WithInteger("id", mcpgo.Required(), mcpgo.Description("Step ID")),
	)
	stDeleteHandler := func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		id, err := req.RequireInt("id")
		if err != nil {
			return errResult(err), nil
		}
		return deleteResult(fmt.Sprintf("api/step/%d/", id), func() error {
			return d.Tandoor.Steps().Delete(ctx, id)
		})
	}

	return []toolDef{
		{tool: list, handler: listHandler},
		{tool: get, handler: getHandler},
		{tool: recipeGet, handler: recipeGetHandler},
		{tool: stCreate, handler: stCreateHandler, write: true},
		{tool: stUpdate, handler: stUpdateHandler, write: true},
		{tool: stPatch, handler: stPatchHandler, write: true},
		{tool: stDelete, handler: stDeleteHandler, write: true},
	}
}
