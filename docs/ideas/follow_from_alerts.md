# Idea: follow an institution straight from `/app/alertas`

Status: note 2026-12-13, not yet refined into a spec. Comes from the live check of PR #24
(`docs/specs/bacen_app_alertas.md` §12, L7).

## 1. Problem

Following an institution works, but the path from the alerts page is confusing (user, 2026-12-13):

1. On `/app/alertas` with no alerts, the "Busque uma instituição para acompanhar" box is a plain GET form to
   `/app/instituicoes?q=…`. The user leaves the alerts page without expecting to.
2. The Instituições list has no follow button, so the user has to guess that they must click the name.
3. Only the institution page has the "Acompanhar" card.

So there are three steps across three pages, and the only explanation is the hint text above the search box. The user
searched, landed on the list, and couldn't find a way to follow.

## 2. Directions

| Option | What changes | Notes |
|---|---|---|
| **A. Inline search on `/app/alertas`** | The search box shows results on the same page (HTMX), each row with "Acompanhar" (and the conglomerado / segmento choices when they apply). One click creates the alert, with the same "Alerta criado" / "Você já acompanha" flash. | Preferred. The user never leaves the alerts page. Reuses `Follow` and its duplicate check (L20). |
| B. Follow from the Instituições list | An "Acompanhar" button on each row of `/app/instituicoes`, for signed-in users. | Helps everywhere, not only from alerts. Can come together with A. |
| C. Keep the flow, explain it better | Rename the button ("Abrir instituição") and add a hint on the list page. | Smallest, but it still takes three steps. |

## 3. Also consider

- Show the search box on `/app/alertas` even when the user already has alerts, not only in the empty state.
- Keep `/app/instituicoes/<raiz>` "Acompanhar" as is. It is the right place when the user is already reading about
  the institution.

## 4. Next step

Turn A (plus B if wanted) into an amendment of `docs/specs/bacen_app_alertas.md` with Gherkin scenarios, then plan.
