---
drover: v1
components:
  - name: component-a
    paths: [charts/component-a/**]
    trigger: merge
    branches: [release]
    targets:
      - repo: org/repo-c
        branches: [master]
    adopts:
      - upstream: org/repo-a
        component: component-a
---
# Release plan: repo-b

Only merges to release are events, so the placeholder chart version on master
never propagates to repo-c.
