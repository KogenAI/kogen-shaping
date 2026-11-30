Feature: Use Shape revision in approval recovery advice
  This feature changes only the four recovery commands. Stable fixtures exercise
  Approve for conflicts, changed packages before readiness and already-passing
  moved-base packages. The shadowed post-readiness diagnostic is evaluated from
  its actual source expression without changing approval or readiness logic.

  Background:
    Given shape-revision-approval-advice: the existing approval fixtures produce the four recovery diagnostics

  Scenario: Recover from an unresolved Git index conflict
    Then shape-revision-approval-advice: the "conflict" refusal is "conflicting paths: app.txt, app.txt, app.txt; resolve conflicts without carrying approval; use kogen intent shape fixture <correction-file> --revise <full-current-sha256> or kogen intent shape fixture <request-file>" with reason "git_conflict"

  Scenario: Recover a changed package before readiness
    Then shape-revision-approval-advice: the "before" refusal is "package changed on the new base; use kogen intent shape fixture <correction-file> --revise <digest> or kogen intent shape fixture <request-file>" with reason "changed_since_approval"

  Scenario: Recover a changed package after readiness
    Then shape-revision-approval-advice: the "after" refusal is "package changed on the new base; use kogen intent shape fixture <correction-file> --revise <digest> or kogen intent shape fixture <request-file>" with reason "changed_since_approval"

  Scenario: Recover an obsolete passing contract on a moved base
    Then shape-revision-approval-advice: the "passing" refusal is "scenarios already pass on the new base; correct the obsolete contract with kogen intent shape fixture <correction-file> --revise <digest>" with reason "not_ready"
