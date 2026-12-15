# Provider signing credentials

GitHub runs the workflow from the tagged commit. Older workflows can still
read repository secrets without approval. Keep the signing key and passphrase
only in the protected `release` environment.

## One-time migration

Pause release tagging and cancel any queued or running releases before
cutover. Verify that [release](https://github.com/artie-labs/terraform-provider-artie/settings/environments)
allows only `v*` tags, requires Engineering approval and prevents self-review.

1. Retrieve the original ASCII-armored private key and passphrase from secure
   storage. Verify the fingerprint against the Terraform Registry signing key
   and test signing locally before removing any credentials.
2. In the `release` environment, create `RELEASE_GPG_PRIVATE_KEY` and
   `RELEASE_GPG_PASSPHRASE` with those values. Confirm both names appear
   under environment secrets.
3. Remove `GPG_PRIVATE_KEY` and `PASSPHRASE` from the repository's
   [Actions secrets](https://github.com/artie-labs/terraform-provider-artie/settings/secrets/actions).
   Until this step is complete, earlier tags can still sign without approval.
4. Check the scopes below. Only the first command should list the two new
   names. Neither of the last two should list any of the four names.

```sh
repo=artie-labs/terraform-provider-artie
gh secret list -R "$repo" --env release
gh secret list -R "$repo"
gh api "repos/$repo/actions/organization-secrets" --paginate --jq '.secrets[].name'
```

Resume tagging once the updated workflow is on `main` and the checks pass.
Before approving each release, verify the tag points to a reviewed commit
on `main` containing the protected workflow. If signing fails, correct the
environment secrets and keep repository copies disabled.
