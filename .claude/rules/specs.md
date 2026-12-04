---
paths:
  - "docs/specs/**"
  - "docs/plans/**"
---

# Specs and plans

- Every spec in `docs/specs/` needs a `## Acceptance Tests` section with Gherkin (`Feature` / `Scenario` / `Given` / `When` / `Then`) covering the happy path, key edge cases and failure modes.
- A spec cannot move to planning (`docs/plans/`) until its Gherkin scenarios are written and reviewed. When asked to plan a spec that has none, write the scenarios first and stop for review.
- Plans and task breakdowns should map back to specific scenarios.
