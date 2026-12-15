// Copyright (c) HashiCorp, Inc.

package provider

import (
	"context"
	"net/http"
	"testing"

	"github.com/LINEMANWongnai/terraform-provider-unleash/internal/unleash"
	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type tagClient struct {
	unleash.ClientWithResponsesInterface
	remote []unleash.TagSchema
	reads  int
	writes []unleash.UpdateTagsJSONRequestBody
	status int
}

func (c *tagClient) ListTagsWithResponse(_ context.Context, _ string, _ ...unleash.RequestEditorFn) (*unleash.ListTagsResponse, error) {
	c.reads++
	return &unleash.ListTagsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		JSON200:      &unleash.TagsSchema{Tags: c.remote},
	}, nil
}

func (c *tagClient) UpdateTagsWithResponse(_ context.Context, _ string, body unleash.UpdateTagsJSONRequestBody, _ ...unleash.RequestEditorFn) (*unleash.UpdateTagsResponse, error) {
	c.writes = append(c.writes, body)
	return &unleash.UpdateTagsResponse{HTTPResponse: &http.Response{StatusCode: c.status}}, nil
}

func TestFeatureTags(t *testing.T) {
	web := unleash.TagSchema{Type: "simple", Value: "web-frontend"}
	other := unleash.TagSchema{Type: "team", Value: "other"}
	old := unleash.TagSchema{Type: "simple", Value: "old"}
	want := []types.String{types.StringValue("simple:web-frontend")}
	before := []types.String{types.StringValue("simple:old")}
	empty := []unleash.TagSchema{}
	for _, tc := range []struct {
		name              string
		previous, desired []types.String
		remote            []unleash.TagSchema
		writes            []unleash.UpdateTagsJSONRequestBody
	}{
		{"omit", before, nil, nil, nil},
		{"create", nil, want, empty, []unleash.UpdateTagsJSONRequestBody{{AddedTags: []unleash.TagSchema{web}, RemovedTags: empty}}},
		{"adopt", nil, want, []unleash.TagSchema{web, other}, nil},
		{"replace", before, want, []unleash.TagSchema{old, other}, []unleash.UpdateTagsJSONRequestBody{{AddedTags: []unleash.TagSchema{web}, RemovedTags: []unleash.TagSchema{old}}}},
		{"clear", before, []types.String{}, []unleash.TagSchema{old, other}, []unleash.UpdateTagsJSONRequestBody{{AddedTags: empty, RemovedTags: []unleash.TagSchema{old}}}},
		{"already removed", before, []types.String{}, []unleash.TagSchema{other}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &tagClient{remote: tc.remote, status: 204}
			r := FeatureResource{providerData: UnleashProviderData{Client: c}}
			if err := r.updateTags(context.Background(), "example", tc.previous, tc.desired); err != nil {
				t.Fatal(err)
			}
			if tc.desired == nil && c.reads != 0 {
				t.Fatal("read unmanaged tags")
			}
			if diff := cmp.Diff(tc.writes, c.writes); diff != "" {
				t.Fatal(diff)
			}
		})
	}
	c := &tagClient{remote: empty, status: 403}
	r := FeatureResource{providerData: UnleashProviderData{Client: c}}
	if err := r.updateTags(context.Background(), "example", nil, want); err == nil {
		t.Fatal("ignored failed update")
	}
	if got := managedTags(want, []unleash.TagSchema{other}); got == nil || len(got) != 0 {
		t.Fatal("expected an empty set after external removal")
	}
}

func TestFeatureTagState(t *testing.T) {
	ctx := context.Background()
	var schema resource.SchemaResponse
	new(FeatureResource).Schema(ctx, resource.SchemaRequest{}, &schema)
	for _, tags := range [][]types.String{nil, {}, {types.StringValue("simple:web-frontend")}} {
		state := tfsdk.State{Schema: schema.Schema}
		if diags := state.Set(ctx, &FeatureResourceModel{Tags: tags}); diags.HasError() {
			t.Fatal(diags)
		}
		var got FeatureResourceModel
		if diags := state.Get(ctx, &got); diags.HasError() {
			t.Fatal(diags)
		}
		if (tags == nil) != (got.Tags == nil) || len(tags) != len(got.Tags) {
			t.Fatalf("round trip %#v -> %#v", tags, got.Tags)
		}
	}
}

func TestParseTag(t *testing.T) {
	for _, invalid := range []string{"", "simple", ":value", "simple: ", " :value"} {
		if _, ok := parseTag(invalid); ok {
			t.Errorf("accepted invalid tag %q", invalid)
		}
	}
	if tag, ok := parseTag("simple:a:b"); !ok || tag.Type != "simple" || tag.Value != "a:b" {
		t.Fatalf("unexpected tag %#v", tag)
	}
}
