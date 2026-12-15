# Provider releases

Create a new `v*` tag on a reviewed commit on `main`. Before approving the
release, verify that the tagged commit's `.github/workflows/release.yml`
declares `environment: release` on the GoReleaser job.

The [release environment](https://github.com/artie-labs/terraform-provider-artie/settings/environments)
allows only `v*` tags and requires approval from an Engineering team member
other than the person who triggered the run.

The job uses the existing repository secrets `GPG_PRIVATE_KEY` and
`PASSPHRASE`. Approval applies to the job. GitHub runs the workflow from
the tagged commit, so a new tag on a commit predating the approval step
can still sign and publish without review.
