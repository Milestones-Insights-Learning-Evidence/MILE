<!--
  MILE (Milestones, Insight, Learning & Evidence) - Backward-Move Reason Prompt Scaffold
  Implementation Target: Phase 4 (First usable workflow slice)
  Reference: docs/adr/ADR-03-backward-move-prompt.md, docs/adr/ADR-04-reason-vocabularies.md
  and docs/IMPLEMENTATION_PLAN.md §3.3 and §5.1

  Planned Phase 4 capabilities:
    * Shown when a move returns HTTP 428 Precondition Required: the move is backward and
      carries no reason, so nothing was committed
    * Offers only the reason list the 428 response names for the person who made the move
      (the intern list or the mentor list) and sends back the code-set version it showed
    * Has no free-text field: there is no OTHER code (DEC11)
-->
<div class="intercept-modal-scaffold" aria-hidden="true"></div>
