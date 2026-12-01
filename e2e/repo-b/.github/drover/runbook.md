---
drover: v1
preconditions:
  - test -f "$DROVER_UPSTREAM_PATH/charts/component-a/Chart.yaml"
gates:
  - helm dependency update .
  - helm template . | kubeconform -strict
wait-for:
  - image-build
  - integration
protected-paths:
  - secrets/**
max-attempts: 3
---
# Runbook: repo-b

Copy the chart directory from the upstream checkout into `charts/component-a/`.

On `master` leave the chart version as the placeholder `0.0.0-dev`. On
`release` also increment the prerelease counter in `Chart.yaml`
(`1.10.0-dev.0` -> `1.10.0-dev.1`). Sign off commits.

If `kubeconform` flags a renamed or deprecated key, inspect the upstream diff
and migrate `values.yaml` accordingly. Do not modify `.github/workflows/`.
