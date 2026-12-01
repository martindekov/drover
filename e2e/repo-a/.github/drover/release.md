---
drover: v1
components:
  - name: component-a
    paths: [charts/component-a/**]
    trigger: merge
    branches: [master]
    targets:
      - repo: org/repo-b
        branches: [master, release]
---
# Release plan: repo-a

A merge to master touching the component-a chart releases it. repo-b takes it
on both its master and release branches.
