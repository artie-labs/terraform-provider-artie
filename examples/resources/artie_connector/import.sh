# Import a connector by using its UUID, which you can find by:
# 1. Go to the pipeline overview page in the Artie UI (for a pipeline that uses this connector)
# 2. Open the dropdown in the top right corner
# 3. Select "View UUIDs" to see all related resource UUIDs
terraform import artie_connector.my_connector <connector_uuid>

# Then print the state and copy it into your terraform config file
# (be sure to remove all read-only fields, like `uuid`):
terraform state show artie_connector.my_connector

# Secrets are imported as `********`, so set each one in your config yourself, or use its `_wo` attribute to keep it out
# of state. The first apply sends them to Artie. A secret you leave out is planned for removal, so check that plan.
