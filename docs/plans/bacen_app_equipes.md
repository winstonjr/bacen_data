# Plan: teams, team alerts, team feeds and tags in `bacen_app`

> Spec: `docs/specs/bacen_app_equipes.md` (E1–E23, decisions E-D1–E-D12 approved) ·
> Checklist: `docs/tasks/bacen_app_equipes.md`

## 1. Delivery: four PRs, one after the other

The spec is too large for one review. Each PR stands alone, has its own migration and leaves `uat` working. Each one
branches from `uat` after the previous PR is merged, so there are no stacked PRs.

| PR | Branch | Scenarios | Migration |
|---|---|---|---|
| 1. Teams and per-account delivery state | `feat/equipes-base` | E1–E6, E22, E23 (route sweep) | 005: teams, members, team audit, `app_alert_deliveries` |
| 2. Team alerts | `feat/equipes-alertas` | E7–E14, E21 (alert part) | 006: `app_alerts.team_id`, `app_alert_email_optin` |
| 3. Team feeds | `feat/equipes-feeds` | E15–E18, E21 (feed part) | 007: `app_custom_feeds.team_id`, new unique index |
| 4. Tags | `feat/equipes-tags` | E19, E20 | 008: `app_alert_tags` (with a Go-computed `tag_key`) |

The spec's §4 describes a single "migration 005". Splitting it into 005–008 doesn't change the final schema.

## 2. Gaps found while planning (to confirm, then added to the spec)

- **E-D13: the creator of a shared alert keeps all of its notifications.** The rule "members see team notifications
  from the day they joined" (E-D6) doesn't apply to the alert's creator (`app_alerts.account_id`). Without this, Ana
  could share an alert she created before joining the team and lose its history, which contradicts E13 ("Ana still
  has 1 unread").
- **E-D14: `app_teams.active_since`.** It is set at creation and on every reactivation. The alert job evaluates a team
  alert from `max(alert.created_at, team.active_since) − 1 day` instead of `alert.created_at − 1 day`. This is how
  E-D11 ("no backfill for the inactive period") is implemented. The spec's `app_teams` gains that column.

## 3. Shape

### 3.1 Domain (`features/bacen_app/domain/teams.go`, `tags.go`)
- `Team{ID, Name, Active, CreatedAt, ActiveSince}`, `Member{AccountID, Name, Email, Role, AddedAt}`, roles
  `RoleAdmin` and `RoleMembro`.
- `ValidateTeamName`: trims the name and checks it is 2–80 characters. Uniqueness is checked in the store.
- `CanLeaveOrDemote(members, accountID)`: the last-admin rule (E-D12).
- `Alert.TeamID int64` (0 = personal) and `Alert.CreatedBy` (the creator's name, for display).
- Permissions:
  - `CanDeleteAlert(a, viewer, role)`: the creator or an admin;
  - `CanHideFeed(f, viewer, role)`: the creator of the current version or an admin.
- `NormalizeTags`: trims, case-insensitive dedupe keeping the first spelling, at most 5 tags, 1–40 characters each,
  no commas. Field errors use the key `tags`.

### 3.2 Ports
- `output.TeamRepo`: create, rename, set active, list with counts, get team, members, add/remove member, set role,
  `TeamOf(accountID)`, team audit (add, last 50).
- `output.AlertRepo` changes:
  - every read takes a `Viewer{AccountID, TeamID, AddedAt}` instead of a bare `accountID`, so scoping lives in a
    single place (the store's `visibleAlerts` SQL fragment);
  - `MarkRead`, `MarkAllRead` and `MarkEmailed` write `app_alert_deliveries` rows.
- `input.Teams` (`/bko`) and `input.MyTeam` (`/app/equipe`), both implemented by `service`.

### 3.3 Store
- **Visibility.** One SQL fragment: an alert is visible to viewer V when `deleted_at IS NULL` and either
  `(team_id IS NULL AND account_id = V)` or `(team_id = V.team AND the team is active)`.
  - A team alert's hit is visible when `h.created_at >= V.added_at` or V is the alert's creator (E-D13).
  - Every list, count and get goes through this fragment, and the isolation test (§5 of the spec) covers each of them.
- **Unread** = visible hits `LEFT JOIN app_alert_deliveries d ON (d.hit_id, d.account_id) = (h.hit_id, V)` with
  `d.read_at IS NULL`.
  - New index `app_alert_hits (alert_id, created_at)`.
  - Target: under 20 ms with 1,000 hits per account, measured on a copy of the live DB.
- **Delivery rows are created lazily,** on read and on e-mail, with `INSERT … ON CONFLICT DO UPDATE`. `AddHits` does
  not fan out per member.
- **Migration 005 copies the old state:** `INSERT INTO app_alert_deliveries SELECT hit_id, al.account_id, read_at,
  emailed_at FROM app_alert_hits h JOIN app_alerts al … WHERE read_at IS NOT NULL OR emailed_at IS NOT NULL`. It then
  drops the index `app_alert_hits_unread` and the columns `read_at` and `emailed_at`. modernc SQLite supports
  `DROP COLUMN`, as migration 004 already does.
- **Feeds (PR 3).**
  - `CurrentFeeds`/`CurrentFeed` keep their meaning: global only (`team_id IS NULL`). Leaving that filter out would
    leak team feeds into the global Feed tab, so it gets its own test.
  - New `TeamFeeds(teamID)` and `TeamFeed(teamID, slug)`.
  - Rules storage is unchanged.
- **Tags (PR 4).** `SetTags(alertID, tags)` replaces the alert's tags in one transaction. `TagsInUse(viewer)` and the
  `tag` filter reuse the visibility fragment.

### 3.4 Service
- **Teams.**
  - `/bko`: create, rename, deactivate or reactivate (which sets `active_since`), add member by e-mail (refused when
    the account is in another team: E3), remove member, set role.
  - `/bko/contas` "criar" gains optional team and role.
  - `/app/equipe`: view, remove, set role, leave. Each action checks the last-admin rule and writes `app_team_audit`.
- **Leaving or removal (E14).** One transaction: delete the membership, the e-mail opt-ins for that team's alerts, and
  the delivery rows for that team's hits.
- **Alerts (PR 2).**
  - Save with owner "Só eu" or "Equipe".
  - Share: set `team_id` and keep the hits and deliveries.
  - "Duplicar como pessoal": a copy with no hits.
  - Delete: the creator or an admin; anyone else gets 403 (E10), and non-members get 404 (E11).
  - The duplicate check (L-D8) is per owner.
  - "Acompanhar" adds "Compartilhar com a equipe" to the flash for members.
- **Alert job (PR 2).**
  - `ActiveAlerts` skips team alerts of inactive teams.
  - The window start is described in E-D14.
  - Immediate e-mail: personal alerts as today; team alerts get one message per opted-in member who is still in the
    team, with the account in the outbox.
  - Digests run per recipient account. Recipients are the owners of personal alerts with e-mail on, plus the opted-in
    members of team alerts. `HitsForDigest(viewer, freq, since)` excludes hits already e-mailed to that account
    (`d.emailed_at`).
- **Feeds (PR 3).**
  - `FeedAdmin` gains a `scope` (global or team id), so the `/bko` editor service is reused.
  - Hiding a feed checks `CanHideFeed`.
  - "Seguir <feed>" on a team feed creates a team alert.

### 3.5 Controllers and views
- **`/bko/equipes`**
  - New `bko_equipes.go` and `bko_equipes.templ`: list, new, team page (members, add by e-mail, roles, deactivate,
    last 50 team audit entries, team feeds read-only in PR 3).
  - All routes are under the `/bko` guard with `@common.CSRFField()`.
  - The `cmd/web` route sweep (K1) covers them automatically, and a test asserts it (E23).
- **`/app/equipe`**: `equipe.templ`, with the members list and admin controls only for admins. The menu shows "Equipe"
  only for members (`Viewer.TeamID != 0`).
- **`/app/alertas`**
  - Two sections, and notifications labeled "equipe".
  - The editor gains the "Dono" radio (members only), "também por e-mail para mim" on team alerts, and, in PR 4, five tag
    inputs. As built, suggestions come from a native `<datalist>` of the tags in use, not an HTMX list: same result, no
    extra route, and a sixth tag can't be typed into the form (the service still refuses it, E20).
  - A chip row for `?tag=`.
- **Feed tab (PR 3)**
  - A group "Equipe <nome>".
  - `/app/feed/equipe/{slug}`: a separate, more specific route; there is no clash with `/app/feed/{slug}` because the
    paths have different depths.
  - Signed-out visitors are redirected to `/app/entrar?next=…`.
  - The team feed editor is at `/app/equipe/feeds…`. As built (PR 3), it is an `/app` page (`TeamFeedEdit`) that shares
    the four rule groups with the alert editor (`ruleFields`) rather than reusing `BkoFeedEdit`, whose `/bko` styling and
    CSRF field don't fit `/app`. Versions, statuses and validation are the same service code (`saveFeed`).
  - The picker and chip routes of the `/app` editors live under `/app/alertas/` (`instituicoes`, `chip`, `vazio`). The
    alert editor used to call `/bko/feeds-personalizados/chip`, which answers 403 to non-operators since `bko_acesso`.

## 4. Tests (map to scenarios)

| PR | Test | Scenarios |
|---|---|---|
| 1 | domain: team name, last-admin rule | E2, E6 |
| 1 | store: migration 005 on a DB holding 10 hits (4 read, 2 e-mailed); digests don't resend | E22 |
| 1 | service: create team, add members, one team per account, `/app/equipe` actions and audit | E1, E3–E6 |
| 1 | controller e2e (`cmd/web`): `/bko/equipes` behind the guard and CSRF; `/app/equipe` 404 for non-members; no e-mails on the page | E1, E4, E23 |
| 1 | unread count timing on a copy of the live DB | §5 |
| 2 | service: one evaluation per team alert; per-member read; per-member opt-in outbox; delete rights; 404 scoping; new member sees 0; sharing keeps the creator's history; leaving cleans opt-ins | E7–E14 |
| 2 | service: deactivate, publish, reactivate → no backfill | E21 |
| 2 | e2e isolation: two teams, every alert route by id and in lists | §5, E11 |
| 3 | store: global feed queries never return team feeds; slug unique per team | E16 |
| 3 | e2e: Feed tab group, `/app/feed/equipe/<slug>` 404 / redirect, versions, hide, follow → team alert | E15–E18, E21 |
| 4 | domain: tag rules; service and e2e: chips, filter, shared tags, unknown tag 200 | E19, E20 |

## 5. Risks

- **The delivery refactor touches every alert read path.** Moving all reads through a `Viewer` makes the compiler find
  each caller, and the existing alertas tests (L1–L20) must keep passing unchanged in PR 1.
- **Leaking across teams.** The single visibility fragment, plus the two-team e2e test, grows with each PR.
- **The unread count query gets heavier,** with a join to deliveries. It is measured in PR 1 before moving on.
