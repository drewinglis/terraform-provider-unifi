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

func TestDeriveMatchingTarget(t *testing.T) {
	cases := []struct {
		name         string
		hasIPs       bool
		hasNetworkID bool
		want         string
	}{
		{name: "neither", hasIPs: false, hasNetworkID: false, want: "ANY"},
		{name: "ips only", hasIPs: true, hasNetworkID: false, want: "IP"},
		{name: "network only", hasIPs: false, hasNetworkID: true, want: "NETWORK"},
		{name: "ips beats network", hasIPs: true, hasNetworkID: true, want: "IP"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := deriveMatchingTarget(tc.hasIPs, tc.hasNetworkID); got != tc.want {
				t.Fatalf("deriveMatchingTarget(%v, %v) = %q, want %q", tc.hasIPs, tc.hasNetworkID, got, tc.want)
			}
		})
	}
}

func TestDeriveCreateAllowRespond(t *testing.T) {
	cases := []struct {
		action string
		want   bool
	}{
		{action: "ALLOW", want: true},
		{action: "BLOCK", want: false},
		{action: "REJECT", want: false},
		{action: "", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			if got := deriveCreateAllowRespond(tc.action); got != tc.want {
				t.Fatalf("deriveCreateAllowRespond(%q) = %v, want %v", tc.action, got, tc.want)
			}
		})
	}
}

func TestMatchingTargetTypeFor(t *testing.T) {
	cases := []struct {
		matchingTarget string
		want           string
	}{
		// Probe-confirmed inline literals: SPECIFIC.
		{matchingTarget: "IP", want: "SPECIFIC"},
		{matchingTarget: "NETWORK", want: "SPECIFIC"},
		{matchingTarget: "REGION", want: "SPECIFIC"},
		// Object reference preserved from prior probe.
		{matchingTarget: "IID", want: "OBJECT"},
		// ANY and unset: empty.
		{matchingTarget: "ANY", want: ""},
		{matchingTarget: "", want: ""},
		// Identity-aware values added in SDK v0.12.0. matching_target_type
		// requirements unknown — fall through to "" until probed.
		{matchingTarget: "CLIENT", want: ""},
		{matchingTarget: "EXTERNAL_SOURCE", want: ""},
		{matchingTarget: "MAC", want: ""},
		{matchingTarget: "USER_IDENTITY", want: ""},
		{matchingTarget: "USER_IDENTITY_ONE_CLICK_VPN", want: ""},
		{matchingTarget: "USER_IDENTITY_ONE_CLICK_WIFI", want: ""},
		{matchingTarget: "VPN_USER", want: ""},
		// Removed in v0.12.0 (controller rejects). The helper returns "" for
		// non-real values; the schema validator rejects them at plan time.
		{matchingTarget: "WEB", want: ""},
		{matchingTarget: "APP", want: ""},
		{matchingTarget: "APP_CATEGORY", want: ""},
		{matchingTarget: "DOMAIN", want: ""},
		{matchingTarget: "PORT_GROUP", want: ""},
		{matchingTarget: "ADDRESS_GROUP", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.matchingTarget, func(t *testing.T) {
			if got := matchingTargetTypeFor(tc.matchingTarget); got != tc.want {
				t.Fatalf("matchingTargetTypeFor(%q) = %q, want %q", tc.matchingTarget, got, tc.want)
			}
		})
	}
}

func TestModifyPlanIndexOnZoneChange(t *testing.T) {
	ctx := context.Background()
	r := &FirewallPolicyResource{}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	sch := schemaResp.Schema
	objType := sch.Type().TerraformType(ctx).(tftypes.Object)

	// policy builds a value with every attribute null except the two zone IDs
	// and index; srcZone may be tftypes.UnknownValue.
	policy := func(srcZone, dstZone interface{}, index int64) tftypes.Value {
		attrs := map[string]tftypes.Value{}
		for name, typ := range objType.AttributeTypes {
			attrs[name] = tftypes.NewValue(typ, nil)
		}
		endpoint := func(name string, zone interface{}) tftypes.Value {
			epType := objType.AttributeTypes[name].(tftypes.Object)
			ep := map[string]tftypes.Value{}
			for n, typ := range epType.AttributeTypes {
				ep[n] = tftypes.NewValue(typ, nil)
			}
			ep["zone_id"] = tftypes.NewValue(tftypes.String, zone)
			return tftypes.NewValue(epType, ep)
		}
		attrs["source"] = endpoint("source", srcZone)
		attrs["destination"] = endpoint("destination", dstZone)
		attrs["index"] = tftypes.NewValue(tftypes.Number, index)
		return tftypes.NewValue(objType, attrs)
	}

	tests := []struct {
		name        string
		plan        tftypes.Value
		wantUnknown bool
	}{
		{"same zones", policy("src", "dst", 10001), false},
		{"source zone changed", policy("other", "dst", 10001), true},
		{"destination zone changed", policy("src", "other", 10001), true},
		{"planned zone unknown", policy(tftypes.UnknownValue, "dst", 10001), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := resource.ModifyPlanRequest{
				State:  tfsdk.State{Schema: sch, Raw: policy("src", "dst", 10001)},
				Plan:   tfsdk.Plan{Schema: sch, Raw: tt.plan},
				Config: tfsdk.Config{Schema: sch, Raw: tt.plan},
			}
			resp := resource.ModifyPlanResponse{Plan: req.Plan}
			r.ModifyPlan(ctx, req, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("ModifyPlan: %v", resp.Diagnostics)
			}

			var index types.Int64
			resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root("index"), &index)...)
			if resp.Diagnostics.HasError() {
				t.Fatalf("GetAttribute: %v", resp.Diagnostics)
			}
			if index.IsUnknown() != tt.wantUnknown {
				t.Errorf("index unknown = %v, want %v (index %v)", index.IsUnknown(), tt.wantUnknown, index)
			}
			if !tt.wantUnknown && index.ValueInt64() != 10001 {
				t.Errorf("index = %v, want 10001", index)
			}
		})
	}
}
