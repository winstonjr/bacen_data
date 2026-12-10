# Idea: team accounts and shared views in `/app`

Status: draft 2026-12-09; **questions answered 2026-12-10; spec in `docs/specs/bacen_app_equipes.md`**. Comes from the
discussion that led to the "no company" amendment of `docs/specs/bacen_app_alertas.md` (§12).

## 1. Why

The main `/app` users are consultants, law firms and investors, not staff at a supervised institution (user, 2026-12-09).
They work in groups: several people in one firm watch the same institutions for the same clients. Today each account
is alone, so:
- every person rebuilds the same alerts;
- nobody can see what a colleague is already following;
- the firm, the natural customer and billing unit, doesn't exist in the system.

A **team** is that firm: an entity of our own, with members, owning alerts and views they all see. It is not an
institution from the BCB registry, and it never needs a CNPJ there.

## 2. What a team could share

| Option | What members see | Effort | Notes |
|---|---|---|---|
| **A. Team alerts** | Alerts owned by the team; every member sees the notifications. | Medium | Biggest day-to-day value. Needs a read state per member (§4). |
| **B. Team feeds** | Custom feeds owned by the team, shown in the Feed tab to members only. | Small–medium | Reuses the custom feed model (`/bko/feeds-personalizados`), today global and published by the back office. |
| **C. Team institution list** | A "Minhas instituições" view for the team (the open question 3 of 2026-12-08). | Small, if derived from A | Could be the union of institutions in team alerts, so there is no second list to maintain. |
| D. Notes and assignments | Comments on items, "who is looking at this". | Large | Collaboration tool territory. Later, if ever. |

Starting point I'd suggest: **A**, then **B**. **C** comes almost free once A exists. **D** stays out.

## 3. Membership and roles

- **One team per account, or none.** Individual accounts keep working. A consultant who serves several clients is
  still one member of their own firm, and clients are not teams in our system. Several teams per account would bring
  a team switcher and per-team context on every page. Avoid it until someone needs it.
- **Two roles:** `admin` (manages members, team alerts and feeds) and `membro` (sees everything; whether they can edit team
  alerts is question 2 in §6). `/bko` operators create teams and the first admin.
- **Invites:** at first the back office creates member accounts as today (one-time link). Later, a team admin invites
  colleagues by e-mail from `/app/equipe`, which needs SMTP (L-D3) or a link the admin copies.
- **Personal alerts stay.** A member has their own alerts and the team's, in two sections of `/app/alertas`.

## 4. Consequences in what exists today

- **Alert ownership:** `app_alerts.account_id` becomes "owner": an account or a team (a nullable `team_id`, exactly one
  of the two set). The rule "another user's alert answers 404" (L9) becomes "an alert you neither own nor share a team
  with answers 404".
- **Read state:** today `app_alert_hits.read_at` is one value per hit. For team alerts each member needs their own
  (Ana read it, Bruno didn't), so a new `app_hit_reads(hit, account_id, read_at)` table. The unread count in the top bar
  then sums personal and team hits.
- **E-mail:** each member opts in per team alert ("também por e-mail para mim"), not the alert as a whole, so one
  colleague's preference doesn't spam the others.
- **Leaving a team:** the member loses its alerts and notifications at once. The team's alerts stay with the team.
- **Deactivating a team:** its alerts stop, and its members keep their personal accounts and alerts.
- **Audit:** team admin actions (members, roles) deserve the same audit log as `/bko` (`app_bko_audit`), or a team
  version of it.
- **Billing:** the team is the obvious billing unit (seats = members). Nothing to build now, but the model shouldn't make
  it awkward.

## 5. Data model sketch

- `app_teams(team_id, name, active, created_at)`
- `app_team_members(team_id, account_id UNIQUE, role, added_at)`, where `UNIQUE(account_id)` enforces one team per
  account.
- `app_alerts.team_id` (nullable), with `account_id` the creator when `team_id` is set.
- `app_hit_reads(alert_id, item_key, account_id, read_at)` and `app_alert_email_optin(alert_id, account_id)`
  for team alerts.
- Team feeds (option B): `team_id` on the custom feed tables, with `NULL` meaning global, as today.

## 6. Questions for the user (answered 2026-12-10)

1. Which shared thing matters first? **Both team alerts (A) and team feeds (B), in the first phase.**
2. Can a `membro` create and edit team alerts? **Yes, any member.**
3. One team per account is enough? **Yes: one team per account, or none.**
4. Who creates member accounts? **The back office creates teams, admins and members, for now.**
5. Is the team the billing unit? **Yes, but no seat limit and no billing code yet.**
6. Group alerts by client? **Yes: free-text tags on alerts (e.g. a client name), with a tag filter on
   `/app/alertas`.**
7. (Asked with the others.) Who edits team feeds? **Any member.**

## 7. Possible phases

1. **T1** (now `docs/specs/bacen_app_equipes.md`): teams and members, managed in `/bko`; team alerts with per-member
   read state and e-mail opt-in; team feeds; tags on alerts; `/app/alertas` in two sections.
2. **T2:** `/app/equipe` for team admins (members, roles, invites).
3. **T3:** "Minhas instituições" derived from team and personal alerts.
4. **T4:** billing hooks (seats), if and when needed.

Each phase gets a spec with Gherkin before any plan, as usual.
