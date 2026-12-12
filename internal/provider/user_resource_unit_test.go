package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestUserModifyPlanNotedOnNameOrNoteChange(t *testing.T) {
	ctx := context.Background()
	r := &UserResource{}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	sch := schemaResp.Schema
	objType := sch.Type().TerraformType(ctx).(tftypes.Object)

	// user builds a value with every attribute null except name, note and
	// noted; any of them may be nil (null) or tftypes.UnknownValue.
	user := func(name, note, noted interface{}) tftypes.Value {
		attrs := map[string]tftypes.Value{}
		for n, typ := range objType.AttributeTypes {
			attrs[n] = tftypes.NewValue(typ, nil)
		}
		attrs["mac"] = tftypes.NewValue(tftypes.String, "b8:27:eb:33:89:2e")
		attrs["name"] = tftypes.NewValue(tftypes.String, name)
		attrs["note"] = tftypes.NewValue(tftypes.String, note)
		attrs["noted"] = tftypes.NewValue(tftypes.Bool, noted)
		return tftypes.NewValue(objType, attrs)
	}

	state := user(nil, nil, false)
	tests := []struct {
		name        string
		config      tftypes.Value
		plan        tftypes.Value
		wantUnknown bool
	}{
		{"nothing changed", user(nil, nil, nil), user(nil, nil, false), false},
		{"name set", user("nut-0", nil, nil), user("nut-0", nil, false), true},
		{"note set", user(nil, "Kitchen", nil), user(nil, "Kitchen", false), true},
		{"name unknown", user(tftypes.UnknownValue, nil, nil), user(tftypes.UnknownValue, nil, false), true},
		{"noted set in config", user("nut-0", nil, false), user("nut-0", nil, false), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := resource.ModifyPlanRequest{
				State:  tfsdk.State{Schema: sch, Raw: state},
				Plan:   tfsdk.Plan{Schema: sch, Raw: tt.plan},
				Config: tfsdk.Config{Schema: sch, Raw: tt.config},
			}
			resp := resource.ModifyPlanResponse{Plan: req.Plan}
			r.ModifyPlan(ctx, req, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("ModifyPlan: %v", resp.Diagnostics)
			}

			var noted types.Bool
			resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root("noted"), &noted)...)
			if resp.Diagnostics.HasError() {
				t.Fatalf("GetAttribute: %v", resp.Diagnostics)
			}
			if noted.IsUnknown() != tt.wantUnknown {
				t.Errorf("noted unknown = %v, want %v (noted %v)", noted.IsUnknown(), tt.wantUnknown, noted)
			}
			if !tt.wantUnknown && noted.ValueBool() {
				t.Errorf("noted = %v, want false", noted)
			}
		})
	}
}
