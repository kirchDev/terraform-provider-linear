# Continuous pipelines only support the default completed stage.
resource "linear_release_pipeline" "scheduled" {
  name = "Scheduled releases"
  type = "scheduled"
}

resource "linear_release_stage" "canary" {
  pipeline_id = linear_release_pipeline.scheduled.id
  name        = "Canary"
  color       = "#f2c94c"
  type        = "started"
  position    = 1
}
