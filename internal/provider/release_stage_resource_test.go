package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// The pipeline already owns this default. Neither adoption, a rejected edit,
// import nor destroy should invoke a stage mutation.
func TestAccReleaseStageKeepsCanonicalDefaults(t *testing.T) {
	row := map[string]any{"id": "stage", "pipeline": map[string]any{"id": "pipeline"}, "name": "Completed", "type": "completed", "color": "#cef000", "position": 2.0, "frozen": false}
	url := graphqlServerURL(t, func(req mockRequest) string {
		switch mockOperationName(req.Query) {
		case "releasePipelineStages":
			if req.Variables["id"] != "pipeline" {
				t.Errorf("wrong pipeline %v", req.Variables)
			}
			if req.Variables["after"] == nil {
				return `{"data":{"releasePipeline":{"id":"pipeline","stages":{"nodes":[],"pageInfo":{"hasNextPage":true,"endCursor":"more"}}}}}`
			}
			if req.Variables["after"] != "more" {
				t.Errorf("wrong stage cursor: %v", req.Variables)
			}
			return graphqlData(t, map[string]any{"releasePipeline": map[string]any{"id": "pipeline", "stages": map[string]any{"nodes": []any{row}, "pageInfo": map[string]any{"hasNextPage": false}}}})
		case "releaseStage":
			if req.Variables["id"] != "stage" {
				t.Error("wrong stage ID")
			}
			return graphqlData(t, map[string]any{"releaseStage": row})
		default:
			t.Errorf("unexpected default stage operation %s", req.Query)
			return `{}`
		}
	})
	config := providerConfig(url) + `
resource "linear_release_stage" "example" {
  pipeline_id = "pipeline"
  type = "completed"
  name = "Completed"
  color = "#cef000"
  position = 2
}
`
	const address = "linear_release_stage.example"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.TestCheckResourceAttr(address, "id", "stage")},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{Config: config, ResourceName: address, ImportState: true, ImportStateVerify: true},
			{Config: strings.Replace(config, "Completed", "Renamed", 1), ExpectError: regexp.MustCompile("Cannot edit a Linear default release stage")},
		},
	})
}

func TestReleaseStageRejectsAmbiguousDefaults(t *testing.T) {
	const row = `{"id":"stage","pipeline":{"id":"pipeline"},"name":"Done","type":"completed","color":"#00ff00","position":2,"frozen":false}`
	plan := releaseStageModel{PipelineID: types.StringValue("pipeline"), Name: types.StringValue("Done"), Type: types.StringValue("completed"), Color: types.StringValue("#00ff00"), Position: types.Float64Value(2)}
	for _, nodes := range []string{row + "," + row, `null`, `{}`, strings.Replace(row, "Done", "Shipped", 1), strings.Replace(row, `"id":"pipeline"`, `"id":"other"`, 1)} {
		r := NewReleaseStageResource().(*releaseStageResource)
		r.client = graphqlServer(t, func(req mockRequest) string {
			return fmt.Sprintf(`{"data":{"releasePipeline":{"id":"pipeline","stages":{"nodes":[%s],"pageInfo":{"hasNextPage":false}}}}}`, nodes)
		})
		if _, err := r.existingDefault(t.Context(), &plan); err == nil {
			t.Errorf("accepted invalid default stage from %s", nodes)
		}
	}
}
