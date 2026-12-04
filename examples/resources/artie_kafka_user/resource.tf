# artie.workspace is the provider with an All environments key, as in the artie_kafka_cluster example.
resource "artie_kafka_user" "consumer" {
  provider     = artie.workspace
  cluster_uuid = artie_kafka_cluster.example.uuid
  username     = "my-app"
}

resource "artie_kafka_user" "admin" {
  provider       = artie.workspace
  cluster_uuid   = artie_kafka_cluster.example.uuid
  username       = "ops-admin"
  access_profile = "admin"
}

output "consumer_password" {
  value     = artie_kafka_user.consumer.password
  sensitive = true
}
