# Spec: `bacen_app` teams: team alerts, team feeds and tags

Status: **implemented 2026-12-18** in four PRs (#31 teams, #32 team alerts, #33 team feeds, #34 tags). Approved
2026-12-15 (E-D1–E-D12); E-D13 and E-D14 were added during planning and approved the same day.
Plan: `docs/plans/bacen_app_equipes.md`.
Idea: `docs/ideas/team_accounts.md` (questions answered 2026-12-10). Builds on `docs/specs/bacen_app_alertas.md`,
including its §12 amendment (accounts have no company; migration 004), and on `docs/specs/bko_acesso.md` (the `/bko`
guard and audit log). IDs here use the prefix **E**.

## 1. Goal

Most `/app` users work in firms (consultancies, law firms, investors) where several people watch the same institutions.
A **team** is that firm: an entity of our own, created in the back office, with members. Its members share:
- **team alerts**, which every member sees, each with their own read state and e-mail choice;
- **team feeds**, custom feeds that only members see in the Feed tab.

Any alert, personal or team, can carry free-text **tags** (e.g. a client's name), and `/app/alertas` filters by tag.
The team is the customer and billing unit. No billing is built here.

## 2. Scope

In:
- `/bko/equipes`: create, rename, deactivate and reactivate teams; add and remove members; set roles `admin` | `membro`.
- `/app/equipe`: every member sees the team and its members. Admins remove members and change roles. A member can
  leave.
- Team alerts: owned by a team, created and edited by any member, per-member read state and per-member e-mail opt-in.
- Team feeds: custom feeds owned by a team, edited by any member in `/app`, shown in the Feed tab only to members.
- Tags on personal and team alerts, and a tag filter on `/app/alertas`.

Out:
- Self-service invites from `/app` (members are created in the back office: idea Q4). Admins can't add members.
- More than one team per account (idea Q3).
- Seat limits, plans, payments (idea Q5).
- Notes, comments or assignments on items.
- Per-member alert frequency (frequency stays a property of the alert).
- Deleting a team (deactivating is enough for now).

## 3. Behaviour

### 3.1 Teams in the back office (`/bko/equipes`)
- The list shows name, members count, team alerts count, team feeds count, active, and created date. It has "Nova
  equipe".
- A team needs a name: unique, case-insensitive, 2–80 characters.
- The team page `/bko/equipes/<id>` shows its members (name, e-mail, role, added date) and "Adicionar membro". That
  adds an existing account picked by e-mail, with a role. Accounts are still created at `/bko/contas` (L1), which gains
  an optional "Equipe" and "Papel" when creating.
- An account belongs to at most one team. Adding an account that is already in another team is refused with "Esta
  conta já é da equipe <nome>". The operator removes it there first.
- Operators can remove members and change roles. They can deactivate a team with "Desativar" and reactivate it.
- Every change goes through the `/bko` guard: operator only, CSRF, and an entry in `app_bko_audit`. The audit object is
  the team id, and for member changes "equipe <id> conta <id>". No e-mails or names are stored in the audit.

### 3.2 The team in `/app` (`/app/equipe`)
- Signed-in members see the team name, the members (name and role, no e-mails) and links to the team alerts and team
  feeds. Accounts without a team get 404, and the menu has no "Equipe" entry for them.
- **Admins** can remove a member and change a member's role.
- **Any member** can leave ("Sair da equipe").
- A team always keeps at least one admin while it has members. The last admin can't leave, be removed or become
  `membro` from `/app`, and gets "A equipe precisa de pelo menos um administrador". The back office can still remove
  them (§3.1).
- These `/app` actions are recorded in `app_team_audit` (who, when, action, object). The last 50 entries are shown on
  `/bko/equipes/<id>`.

### 3.3 Team alerts
- **Owner.** An alert belongs either to its account (personal, as today) or to a team. For a team alert,
  `account_id` is the member who created it, shown as "criado por <nome>".
- **Creating.** The alert editor (`/app/alertas/nova`, `/app/alertas/<id>`) has "Dono": "Só eu" or "Equipe <nome>".
  The choice only appears for team members, and new alerts default to "Só eu".
- **"Acompanhar" on an institution page** (alertas §12) creates a personal alert. For team members, the "Alerta
  criado" message also offers "Compartilhar com a equipe".
- **Sharing.** The creator of a personal alert can share it with their team. It becomes a team alert, keeping its
  notifications, and the creator's read state is kept. A team alert can't become personal again; "Duplicar como
  pessoal" makes a personal copy with no notifications.
- **Who can do what:**
  - Any member can see and edit a team alert, pause it, and change its tags.
  - Only its creator or a team admin can delete it.
  - Anyone else, including former members, gets 404 for its id. This extends L9.
- **Duplicates** (L-D8) are checked per owner: a member's personal alert and the team's alert may have the same rules.
- **Matching.** The alert job (alertas §3.5) evaluates a team alert once, not once per member, while the team is
  active.
- **Read state per member.** Each member reads, and marks as read, their own copy of a team alert's notifications.
  "Marcar todas" only affects the member who clicked it.
- **New members** see a team alert's notifications created from the moment they joined, not older ones. That avoids
  hundreds of unread notifications on day one.
- **E-mail per member.** For a team alert, "também por e-mail" becomes "também por e-mail para mim". Each member opts in
  or out without changing it for the others.
  - Frequency stays a property of the alert, so every opted-in member gets the same immediate messages or digests.
  - Each message goes to `app_email_outbox` with that member's account.
- **Unread count.** The top bar sums the member's unread notifications from personal alerts and from team alerts.
- **`/app/alertas` layout:** two sections, "Meus alertas" and "Alertas da equipe <nome>". Notifications from both are
  listed together, newest first and unread first, with a label saying which alert (and, for team alerts, "equipe").

### 3.4 Team feeds
- **Owner.** A custom feed belongs to the back office (global, as today: `team_id` empty) or to a team.
- **Editor.** Team feeds are edited at `/app/equipe/feeds`:
  - it's the same editor as `/bko/feeds-personalizados`, with the same four rule groups, preview and append-only
    versions;
  - any member can create and edit them;
  - statuses are `rascunho` (only in the editor), `publicado` (in the Feed tab for members) and `oculto`.
- **Slugs.** A team feed's slug is unique within the team. It may repeat a global feed's slug or another team's.
- **Feed tab.** Members see "Todos", the published global feeds, then a group "Equipe <nome>" with the team's
  published feeds by position. Non-members and signed-out visitors see no team feeds.
- **Pages.** A team feed is shown at `/app/feed/equipe/<slug>`, which needs sign-in.
  - Non-members get 404, so other teams can't tell whether it exists.
  - Signed-out visitors are sent to sign-in and back.
- **Suggestions.** `/app/alertas` offers "Seguir <feed>" for the team's published feeds as well as the global ones. For
  a team feed the suggestion creates a team alert. For a global feed it creates a personal alert, as today.
- **Deleting.** Team feeds are never deleted: only the creator of the current version or an admin can hide them
  ("Ocultar"). Old versions stay, append-only.
- **Audit.** `/bko/feeds-personalizados` lists only global feeds. Operators see team feeds read-only on
  `/bko/equipes/<id>`.

### 3.5 Tags on alerts
- Any alert can have up to 5 tags:
  - free text, 1–40 characters, trimmed;
  - compared case-insensitively ("Cliente A" and "cliente a" are one tag), with the first spelling kept;
  - no commas.
- The editor suggests tags as you type. Suggestions come from the tags on the alerts the user can see: their own and
  their team's.
- Anyone who can edit the alert can edit its tags, so team alert tags are shared by the team.
- `/app/alertas?tag=<tag>` filters both the alert lists and the notifications to alerts with that tag. A chip row lists
  the tags in use. "Todas" clears the filter. An unknown tag shows empty lists, not an error.
- Tags never leave `bacen_app`: not in e-mails, not in the audit.

### 3.6 Leaving, removal, deactivation
- **When an account leaves or is removed from a team,** at once:
  - it no longer sees, or receives e-mail for, team alerts and team feeds;
  - its sessions stay, but team pages answer 404 for it;
  - its e-mail opt-ins and read state for that team are deleted;
  - its personal alerts stay;
  - team alerts and team feeds it created stay with the team, still labeled "criado por <nome>".
- **When a team is deactivated:**
  - its alerts are not evaluated and send no e-mail;
  - its feeds disappear from the Feed tab, and `/app/equipe` answers 404;
  - nothing is deleted;
  - members keep their accounts and personal alerts;
  - reactivating restores everything. Notifications for items published while the team was inactive are not created
    afterwards: like a new alert, only items published after reactivation (minus one day) count.
- **When an account is deactivated** (L16), its membership stays, so it comes back if the account is reactivated.

## 4. Data model (`bacen_app` migration 005)

- `app_teams(team_id, name, active, created_at, deactivated_at, active_since)` (E-D14), unique `name COLLATE NOCASE`.
- `app_team_members(account_id PRIMARY KEY, team_id, role CHECK (role IN ('admin','membro')), added_at)`. The primary
  key on `account_id` is the "one team per account" rule.
- `app_team_audit(audit_id, team_id, account_id, action, object, created_at)`.
- `app_alerts`: add `team_id INTEGER NULL REFERENCES app_teams`. `account_id` stays NOT NULL (the creator).
  - Personal alert: `team_id IS NULL`.
  - Team alert: `team_id` set; the existing `email` column is not used.
- `app_alert_email_optin(alert_id, account_id)`, primary key on both: the members who want e-mail for a team alert.
- `app_alert_deliveries(hit_id, account_id, read_at, emailed_at)`, primary key `(hit_id, account_id)`. It holds the
  per-account read and e-mail state for every hit, personal and team:
  - The migration copies the existing `app_alert_hits.read_at` and `emailed_at` into it for the alert owner, then drops
    those two columns and the index `app_alert_hits_unread` (E-D5).
  - "Unread for account A" means a hit of an alert A can see, created after A's `added_at` for team alerts, with no
    delivery row for A or one with `read_at` empty.
- `app_alert_tags(alert_id, tag, tag_key)`, unique `(alert_id, tag_key)`, indexed on `tag_key`. As built (PR 4), `tag_key`
  is the Unicode lower case computed in Go, because `COLLATE NOCASE` only folds ASCII ("AÇÃO" ≠ "ação").
- `app_custom_feeds`: add `team_id INTEGER NULL REFERENCES app_teams`. The current-version unique index becomes
  `(COALESCE(team_id, 0), slug) WHERE version_status = 'current'`.

## 5. Non-functional

- No new external dependency.
- **Alert job:** the target stays under 2 s for 100 alerts (alertas §5). Team alerts are evaluated once each. Fanning
  out per member only happens for e-mail opt-ins and unread counts, at read time.
- **Unread count:** one query per page view, as today, under 20 ms on the live DB with 1,000 hits per account.
- **Isolation:** every `/app` query for alerts, hits, tags and feeds is scoped to the viewer's account and their
  current team. An end-to-end test confirms that a second team sees none of the first team's alerts, notifications,
  tags or feeds, by id, by slug, or in lists.
- **Personal data:** `/app/equipe` never shows members' e-mails. Audit rows store ids only.

## 6. Decisions (to review)

| # | Decision | Review |
|---|---|---|
| E-D1 | One team per account, or none, enforced by the primary key of `app_team_members` (idea Q3). | Ok |
| E-D2 | Teams and memberships are created in `/bko` only. Admins in `/app` can remove members, change roles and leave, but not add (idea Q4). | Ok |
| E-D3 | Any member creates and edits team alerts and team feeds (idea Q2 and Q7). Deleting a team alert or hiding a team feed is limited to its creator or an admin. | Ok |
| E-D4 | Frequency belongs to the alert. E-mail is a per-member opt-in for team alerts. | Ok |
| E-D5 | Read and e-mail state move to one per-account table (`app_alert_deliveries`) for personal and team alerts alike, instead of a second path for team alerts only. Existing `read_at` and `emailed_at` are migrated. | ok |
| E-D6 | New members see team notifications from the day they joined, not the team's whole history. | Ok |
| E-D7 | A personal alert can be shared with the team, keeping its notifications. A team alert can't go back to personal; "Duplicar como pessoal" copies it. | Ok |
| E-D8 | Team feeds live at `/app/feed/equipe/<slug>` and are edited at `/app/equipe/feeds` with the `/bko` editor reused. Slugs are unique per team. | Ok |
| E-D9 | Team pages answer 404, not 403, to non-members, so their existence doesn't leak. | Ok |
| E-D10 | Tags: up to 5 per alert, 1–40 characters, case-insensitive, shared on team alerts. `?tag=` filters both alerts and notifications (idea Q6). | ok |
| E-D11 | Deactivating a team keeps all its data. Reactivation doesn't backfill notifications for the inactive period. | ok |
| E-D12 | The last admin can't leave or be demoted from `/app`. Only the back office can remove them. | ok |
| E-D13 | The new-member cutoff (E-D6) doesn't apply to the alert's creator, so sharing a personal alert never hides its history from the creator (E13). | ok |
| E-D14 | `app_teams.active_since` is set at creation and on reactivation. A team alert is evaluated from `max(alert created, active_since) − 1 day`, which implements E-D11. | ok |

## 7. Acceptance Tests

```gherkin
Feature: teams, team alerts, team feeds and tags in /app

  Background:
    Given the accounts "ana@example.com", "bia@example.com", "caio@example.com" and "davi@example.com"

  @E1
  Scenario: The back office creates a team and adds members
    Given I am signed in as an operator
    When I create the team "Escritório Exemplo" at /bko/equipes
    And I add "ana@example.com" as "admin" and "bia@example.com" as "membro"
    Then /bko/equipes lists "Escritório Exemplo" with 2 members
    And app_bko_audit has one entry per change, with ids and no e-mails

  @E2
  Scenario: Team name validation
    Given the team "Escritório Exemplo" exists
    When I create a team named "escritório exemplo" or a team with an empty name
    Then the form shows the error next to the field and nothing is saved

  @E3
  Scenario: One team per account
    Given "bia@example.com" is in "Escritório Exemplo"
    When I add "bia@example.com" to the team "Gestora Exemplo"
    Then I see "Esta conta já é da equipe Escritório Exemplo" and nothing changes

  @E4
  Scenario: Members see their team, others get 404
    When "bia@example.com" opens /app/equipe
    Then they see "Escritório Exemplo" with Ana (admin) and Bia (membro) and no e-mail addresses
    When "caio@example.com", who has no team, opens /app/equipe
    Then the answer is 404 and their menu has no "Equipe" entry

  @E5
  Scenario: Admins manage members in /app, members can leave
    Given "caio@example.com" was added to "Escritório Exemplo" as "membro"
    When "ana@example.com" changes Caio's role to "admin" and then removes Caio
    Then Caio is no longer in the team and app_team_audit has two entries
    When "bia@example.com" clicks "Sair da equipe"
    Then Bia is no longer in the team and keeps their personal alerts

  @E6
  Scenario: The team keeps an admin
    Given "ana@example.com" is the only admin of "Escritório Exemplo", which has other members
    When Ana clicks "Sair da equipe" or changes their own role to "membro"
    Then they see "A equipe precisa de pelo menos um administrador" and nothing changes
    And a "membro" sees no controls to remove members or change roles

  @E7
  Scenario: Create a team alert and share notifications
    Given "ana@example.com" and "bia@example.com" are in "Escritório Exemplo"
    When Ana creates an alert on 34.337.707 with "Dono: Equipe Escritório Exemplo"
    And a comunicado citing 34.337.707 is indexed and the alert job runs
    Then both Ana and Bia have one unread notification for it
    And the alert job evaluated the alert once

  @E8
  Scenario: Read state is per member
    Given Ana and Bia each have one unread notification from a team alert
    When Bia marks it as read
    Then Bia's unread count drops by one and Ana's does not change
    When Ana clicks "marcar todas"
    Then only Ana's notifications are marked as read

  @E9
  Scenario: E-mail opt-in is per member
    Given the team alert "BMP" has frequency "imediato"
    And Ana ticked "também por e-mail para mim" and Bia did not
    When the alert job creates a notification for "BMP"
    Then the outbox has one message, to Ana's account, and none to Bia's

  @E10
  Scenario: Any member edits, only creator or admin deletes
    Given the team alert "BMP" created by Ana
    When Bia, a "membro", changes its frequency to "diario"
    Then the alert is saved for the whole team
    And Bia sees no "Excluir" on it, and posting the delete answers 403
    When Ana deletes it
    Then it disappears for every member

  @E11
  Scenario: Team alerts are invisible outside the team
    Given the team alert 7 of "Escritório Exemplo"
    When "caio@example.com" opens /app/alertas/7 or posts to edit it
    Then the answer is 404
    And Caio's /app/alertas, unread count and notifications show nothing from it

  @E12
  Scenario: New members don't inherit old notifications
    Given the team alert "BMP" has 30 notifications from last month
    When "davi@example.com" is added to the team today
    Then Davi's unread count is 0
    When a new notification is created for "BMP"
    Then Davi has one unread notification

  @E13
  Scenario: Share a personal alert with the team
    Given Ana's personal alert "Concorrentes" with 3 notifications, 1 unread
    When Ana chooses "Compartilhar com a equipe"
    Then "Concorrentes" is listed under "Alertas da equipe Escritório Exemplo"
    And Ana still has 1 unread for it, and Bia sees the notifications created since Bia joined
    And the alert offers "Duplicar como pessoal" but no way back to personal

  @E14
  Scenario: Leaving the team removes access at once
    Given Bia opted in to e-mail for the team alert "BMP"
    When Bia is removed from the team
    Then Bia's next request to /app/alertas shows no team alerts and /app/alertas/<id of BMP> answers 404
    And the next notification for "BMP" puts nothing in the outbox for Bia
    And team alerts created by Bia stay with the team, labeled "criado por Bia"

  @E15
  Scenario: Team feeds are edited by any member and shown only to members
    When Bia creates the team feed "carteira" at /app/equipe/feeds with two institutions and publishes it
    Then Ana and Bia see "carteira" under "Equipe Escritório Exemplo" in the Feed tab
    And /app/feed/equipe/carteira lists matching items with "por que aparece"
    And Caio's Feed tab has no team group and /app/feed/equipe/carteira answers 404 for Caio
    And a signed-out visitor is sent to /app/entrar?next=/app/feed/equipe/carteira

  @E16
  Scenario: Team feed slugs are scoped to the team
    Given a published global feed "parceiros"
    When Bia creates a team feed with slug "parceiros"
    Then it is saved, and /app/feed/parceiros still shows the global feed
    When Bia creates a second team feed "parceiros" in the same team
    Then the form says the slug is in use and nothing is saved

  @E17
  Scenario: Team feed versions and hiding
    Given the team feed "carteira" published by Bia
    When Ana edits its rules and saves
    Then a new version is current and the previous one is kept
    When Ana hides it
    Then it leaves the Feed tab, and /bko/feeds-personalizados still lists only global feeds

  @E18
  Scenario: Following a team feed creates a team alert
    Given the team feed "carteira" is published
    When Bia clicks "Seguir carteira" on /app/alertas
    Then a team alert with the feed's rules exists, visible to Ana

  @E19
  Scenario: Tags and the tag filter
    Given Ana tags the team alert "BMP" with "Cliente A" and their personal alert "Concorrentes" with "cliente a"
    Then /app/alertas shows one chip "Cliente A"
    When Ana opens /app/alertas?tag=cliente%20a
    Then both alerts and only their notifications are listed
    When Bia opens /app/alertas?tag=Cliente%20A
    Then Bia sees "BMP" but not Ana's personal "Concorrentes"

  @E20
  Scenario: Tag validation
    When I save an alert with six tags, a tag of 41 characters, or a tag with a comma
    Then the form shows the error next to the tags field and nothing is saved
    When I open /app/alertas?tag=inexistente
    Then the lists are empty and the page answers 200

  @E21
  Scenario: Deactivating and reactivating a team
    Given "Escritório Exemplo" has the team alert "BMP" and the team feed "carteira"
    When an operator deactivates the team
    Then the alert job skips "BMP", the Feed tab has no team group, and /app/equipe answers 404 for members
    And members keep their accounts and personal alerts
    When items citing 34.337.707 are published and then the operator reactivates the team
    Then "BMP" and "carteira" are back, and no notification is created for items published while the team was inactive

  @E22
  Scenario: Migration keeps existing read and e-mail state
    Given before migration 005 Ana has 10 notifications, 4 read and 2 e-mailed
    When migration 005 runs
    Then Ana still has 6 unread, and the daily digest does not resend the 2 e-mailed ones

  @E23
  Scenario: Teams keep bacen_app's boundaries
    Then bacen_app still reads only the views of its spec §3 and writes only app_* tables
    And every /bko/equipes route is behind the /bko guard (route sweep of bko_acesso K1)
```

## 8. Plan outline (detailed in `docs/plans/` once this spec is approved)

1. Migration 005 (E22 first: copy read and e-mail state, then drop the columns). Domain: team, role and tag
   validation, ownership rules. Ports.
2. Store: teams, members, team audit, deliveries, opt-ins, tags, `team_id` on alerts and feeds, scoped queries.
3. Service:
   - `/bko` team management (E1–E3, E21);
   - `/app/equipe` (E4–E6);
   - team alerts, sharing, delete rights and 404 scoping (E7, E10, E11, E13, E14);
   - deliveries and unread counts (E8, E12, E22);
   - per-member e-mail in the alert job (E9);
   - team feeds (E15–E18);
   - tags and the filter (E19, E20).
4. Controllers and views: `/bko/equipes…`, `/app/equipe…`, the alert editor's "Dono" and tags, the two sections on
   `/app/alertas`, the Feed tab group, `/app/feed/equipe/<slug>`.
5. End-to-end test with two teams (isolation, §5). The `cmd/web` route sweep picks up the new `/bko` routes (E23).
   Docs (`docs/architecture.md`, `CLAUDE.md`). PR.
