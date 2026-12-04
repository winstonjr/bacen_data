---
paths:
  - "**/*.templ"
  - "**/*_templ.go"
---

# templ views

- `.templ` files are the source of truth. `*_templ.go` files are generated, so never edit them by hand. A hook runs `templ generate` after every `.templ` edit; run it manually if the hook is unavailable.
- Views live in `features/<name>/adapter/input/view/` and wrap pages in the base layout from `features/common`.
- Port markup and Tailwind classes from `docs/base_template/` (visual reference only). Do not bring in its webpack build, jQuery or chart scripts.
- Use HTMX 2 attributes (`hx-get`, `hx-post`, `hx-target`, `hx-swap`) for interactivity instead of custom JS. Partial-update handlers return a fragment component, not the full layout.
