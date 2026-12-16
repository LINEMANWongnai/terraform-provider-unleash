// Copyright (c) HashiCorp, Inc.

package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/LINEMANWongnai/terraform-provider-unleash/internal/unleash"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type featureTagValidator struct{}

func (featureTagValidator) Description(context.Context) string {
	return "Each tag must have a non-empty type and value separated by a colon."
}

func (v featureTagValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v featureTagValidator) ValidateSet(ctx context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	for _, elem := range req.ConfigValue.Elements() {
		if elem.IsUnknown() {
			continue
		}
		tag, ok := elem.(types.String)
		if _, valid := parseTag(tag.ValueString()); !ok || !valid {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid feature tag", v.Description(ctx))
		}
	}
}

func parseTag(s string) (unleash.TagSchema, bool) {
	kind, value, _ := strings.Cut(s, ":")
	return unleash.TagSchema{Type: kind, Value: value}, strings.TrimSpace(kind) != "" && strings.TrimSpace(value) != ""
}

func (r *FeatureResource) listTags(ctx context.Context, name string) ([]unleash.TagSchema, error) {
	resp, err := r.providerData.Client.ListTagsWithResponse(ctx, name)
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil || resp.JSON200.Tags == nil {
		return nil, fmt.Errorf("invalid tag list for %s (status %d)", name, resp.StatusCode())
	}
	return resp.JSON200.Tags, nil
}

// Only track tags previously managed by Terraform. A missing managed tag
// disappears from state so the next plan will restore it.
func managedTags(previous []types.String, remote []unleash.TagSchema) []types.String {
	present := tagIndex(remote)
	found := make([]types.String, 0, len(previous))
	for _, tag := range previous {
		if _, ok := present[tag.ValueString()]; ok {
			found = append(found, tag)
		}
	}
	return found
}

func tagIndex(remote []unleash.TagSchema) map[string]unleash.TagSchema {
	present := make(map[string]unleash.TagSchema, len(remote))
	for _, tag := range remote {
		present[tag.Type+":"+tag.Value] = tag
	}
	return present
}

func (r *FeatureResource) updateTags(ctx context.Context, name string, previous, desired []types.String) error {
	if desired == nil || (len(desired) == 0 && len(previous) == 0) {
		return nil
	}
	remote, err := r.listTags(ctx, name)
	if err != nil {
		return err
	}
	present := tagIndex(remote)
	changes := unleash.UpdateTagsJSONRequestBody{
		AddedTags:   []unleash.TagSchema{},
		RemovedTags: []unleash.TagSchema{},
	}
	for _, item := range desired {
		raw := item.ValueString()
		tag, valid := parseTag(raw)
		if !valid {
			return fmt.Errorf("invalid tag for %s: expected type:value", name)
		}
		if _, exists := present[raw]; !exists {
			changes.AddedTags = append(changes.AddedTags, tag)
		}
		delete(present, raw)
	}
	// Only remove previously managed tags that are still present and no longer desired.
	for _, item := range previous {
		if tag, exists := present[item.ValueString()]; exists {
			changes.RemovedTags = append(changes.RemovedTags, tag)
		}
	}
	if len(changes.AddedTags)+len(changes.RemovedTags) == 0 {
		return nil
	}
	resp, err := r.providerData.Client.UpdateTagsWithResponse(ctx, name, changes)
	if err != nil {
		return err
	}
	if resp.StatusCode() < 200 || resp.StatusCode() >= 300 {
		return fmt.Errorf("failed to update tags for %s (status %d)", name, resp.StatusCode())
	}
	return nil
}
