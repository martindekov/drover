---
drover: v1
preconditions:
  - helm show chart component-a --repo https://charts.example.org
gates:
  - helm dependency update .
wait-for: [integration]
---
# Runbook: repo-c

Run the repository script that bumps the dependency version in the consumer
chart's `Chart.yaml` and refreshes the lock file. Use the chart version from
the upstream checkout.
