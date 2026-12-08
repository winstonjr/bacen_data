# Plan: `bacen_refined`, first slice (rule-based events)

> Spec: `docs/specs/bacen_refined.md` (written 2026-12-07, review pending) · Checklist: `docs/tasks/bacen_refined.md`
> Branch: `feat/bacen-refined` from `uat` · Slice: `features/bacen_refined/`

## Scenario index
R1 liquidation decreed · R2 liquidation comunicado · R3 end of liquidation · R4 change of control · R5 board
appointments · R6/R7 declarações · R8 market and rates · R9 inquiry and cancellation · R10 CNPJ and process · R11
hyphenated text · R12 no rule · R13 incremental and rules version · R14 contract view with DOU · R15 back office ·
R16 boundaries.

## Layout
```
features/bacen_refined/
  domain/     text (PlainText, Fold with span mapping, de-hyphenation), cnpj (CNPJ/CGC, processes), names
              (registry name matcher), rules (lexicon, RulesVersion), classify (Classifier)
  port/       input (Classifier, Status), output (Repo, StatusReader, Clock)
  service/    Run (incremental by content hash and rules version, batches of 500), Snapshot, Samples, Lookup
  store/      001_init.sql (ref_* tables, view ref_eventos), store.go, status.go
  sync/       scheduler (5 min; waits for the source views)
  adapter/input/  GET /bko/refined
```

## Choices
1. Rules in Go with a version constant; spans mapped back to the plain text through `Folded`.
2. Ementa first (confidence 0.9); the text lead (first 600 characters) only when the ementa gives nothing
   (0.7); declarações resolved over the 4,000-character window.
3. Institutions: the ementa's when it names any, else the text's; only raízes present in `cad_instituicao`.
4. `ref_eventos` unions the DOU decisions (mapped codes) so consumers read one contract.
5. Same DB file (open decision R-D1).

## Phases
A domain (R1–R12) · B store + service (R13, R14) · C scheduler, page, wiring (R15) · D e2e, boundary test (R16),
live run (§11), PR.
