---
drover: v1
components:
  - name: consumer
    adopts:
      - upstream: org/repo-b
        component: component-a
---
# Release plan: repo-c

Terminal repository: adopts component-a from repo-b and releases nothing.
