# Tasks: teams, team alerts, team feeds and tags

Spec: `docs/specs/bacen_app_equipes.md` (E1–E23) · Plan: `docs/plans/bacen_app_equipes.md`

- [x] 0. Spec review (E-D1–E-D12 approved)
- [x] 0b. Confirm E-D13 (creator keeps a shared alert's history) and E-D14 (`active_since`), then add them to the spec

## PR 1: teams and per-account delivery state (`feat/equipes-base`)
- [x] 1.1 Migration 005: `app_teams` (with `active_since`), `app_team_members`, `app_team_audit`, `app_alert_deliveries` with the copy, drop `read_at`/`emailed_at` (E22)
- [x] 1.2 Domain: team name, roles, last-admin rule (E2, E6)
- [x] 1.3 Read and e-mail state via deliveries; L1–L20 still pass (alert reads move to a `Viewer` scope in PR 2, where team alerts need it)
- [x] 1.4 `/bko/equipes` list, new, team page, members, roles, deactivate/reactivate; `/bko/contas` team and role (E1–E3)
- [x] 1.5 `/app/equipe` and the menu entry; remove, role, leave; team audit (E4–E6)
- [x] 1.6 Route sweep and CSRF (E23); unread count timing on a live DB copy
- [x] 1.7 Docs (`architecture.md`, `CLAUDE.md`), PR

## PR 2: team alerts (`feat/equipes-alertas`)
- [x] 2.1 Migration 006: `app_alerts.team_id`, `app_alert_email_optin`
- [x] 2.2 Visibility fragment, 404 scoping, delete rights (E10, E11)
- [x] 2.3 Editor "Dono", share, "Duplicar como pessoal", "Acompanhar" flash (E7, E13)
- [x] 2.4 Per-member read, new-member cutoff, creator exception (E8, E12, E-D13)
- [x] 2.5 Alert job: one evaluation, per-member e-mail and digests, inactive teams, `active_since` window (E7, E9, E21)
- [x] 2.6 Leaving cleans opt-ins and deliveries (E14)
- [x] 2.7 `/app/alertas` two sections; two-team isolation e2e; PR

## PR 3: team feeds (`feat/equipes-feeds`)
- [x] 3.1 Migration 007: `app_custom_feeds.team_id`, unique index per team; global queries stay global (E16)
- [x] 3.2 Editor at `/app/equipe/feeds` (an `/app` page sharing the rule fields; plan §3.5); versions; hide rights (E15, E17)
- [x] 3.3 Feed tab group, `/app/feed/equipe/{slug}` (404, sign-in redirect) (E15)
- [x] 3.4 "Seguir" on team feeds creates a team alert (E18); `/bko/equipes/<id>` lists team feeds; deactivation (E21)
- [x] 3.5 Isolation e2e extended; PR

## PR 4: tags (`feat/equipes-tags`)
- [x] 4.1 Migration 008: `app_alert_tags`; domain tag rules (E20)
- [x] 4.2 Editor tags input with suggestions; chip row; `?tag=` filter (E19, E20)
- [x] 4.3 Isolation e2e extended; docs; PR
