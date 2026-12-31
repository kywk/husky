# GitLab contract fixtures

English | [繁體中文](README.zh-TW.md)

These files are written by hand to match the response shapes in the GitLab REST API v4 and webhook documentation. **They were not recorded from a live instance.** All values are fictional, and the host is always `gitlab.example`.

When a GitLab instance is available, replace each file with a recording. Before you commit, remove host names, user data and tokens. Keep the field names and nesting, and change identifiers back to the values that `contract_test.go` uses.

`deployment_evidence.json` is the `husky-deployment.json` that a CI job outputs. Husky defines its format.
