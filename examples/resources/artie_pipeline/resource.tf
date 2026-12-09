resource "artie_pipeline" "postgres_to_snowflake" {
  name               = "PostgreSQL to Snowflake"
  source_reader_uuid = artie_source_reader.postgres.uuid
  tables = {
    "public.account" = {
      name                = "account"
      schema              = "public"
      enable_history_mode = true
    },
    "public.company" = {
      name   = "company"
      schema = "public"
    }
  }
  destination_connector_uuid = artie_connector.snowflake.uuid
  destination_config = {
    database = "ANALYTICS"
    schema   = "PUBLIC"
  }
  soft_delete_rows                = true
  include_artie_updated_at_column = true
  turbo_warehouse                 = "ARTIE_WEB_WH_LARGE"
  turbo_row_threshold             = 500000
  turbo_latency_threshold_minutes = 30
}

# A DynamoDB pipeline that backfills from an existing DynamoDB export to S3.
# Leave `dynamodb_backfill_config` out to keep a config set in the dashboard.
resource "artie_pipeline" "dynamodb_to_databricks" {
  name                       = "DynamoDB to Databricks"
  source_reader_uuid         = artie_source_reader.dynamodb.uuid
  destination_connector_uuid = artie_connector.databricks.uuid
  tables = {
    "orders" = {
      name = "orders"
    }
  }
  destination_config = {
    database = "analytics"
    schema   = "dynamodb"
  }
  dynamodb_backfill_config = {
    enabled    = true
    export_arn = "arn:aws:dynamodb:us-east-1:123456789012:table/orders/export/01700000000000-abcdef12"
    # To start a new export instead, set `bucket` (and optionally `optional_folder`) and leave out `export_arn`.
  }
}
