# Kafka clusters belong to the whole company, so manage them with a key that has access to All environments
# (full access, or the kafka scopes).
variable "artie_workspace_api_key" {
  type      = string
  sensitive = true
}

provider "artie" {
  alias   = "workspace"
  api_key = var.artie_workspace_api_key
}

resource "artie_kafka_cluster" "example" {
  provider      = artie.workspace
  name          = "my-kafka-cluster"
  region        = "us-east-1"
  instance_type = "m8g.xlarge"
  brokers       = 3
  storage_gib   = 100
  allowed_cidrs = ["10.0.0.0/16"]

  tiered_storage = {
    local_retention_ms = 604800000 # 7 days
  }

  storage_autoscale = {
    max_gib = 500
  }
}
