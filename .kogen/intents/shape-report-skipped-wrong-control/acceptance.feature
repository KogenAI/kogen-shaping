Feature: Shape reports its wrong-implementation control outcome
  This feature reproduces the Brand Identity r4 and r5 no-report shape locally:
  the existing unpassable_check recorded ok=true, a skipped reason and zero
  observed control steps after a step-load JSON.parse TypeError. r4 Shape
  exited 0 but its operator log and native provenance omitted the skip and cause.

  Scenario: A generated step cannot load under the control
    When shape-report-skipped-wrong-control: Shape checks the generated steps in the "load" fixture
    Then shape-report-skipped-wrong-control: the operator result and durable records say the control "skipped"
    And shape-report-skipped-wrong-control: the skip retains the no-report cause "TypeError: Cannot convert object to primitive value at JSON.parse" within the 200 character excerpt
    And shape-report-skipped-wrong-control: the retained control steps are
      """
      []
      """
    And shape-report-skipped-wrong-control: publication still requires separate native approval

  Scenario: Valid control output supplies the observed verdicts
    When shape-report-skipped-wrong-control: Shape checks the generated steps in the "normal" fixture
    Then shape-report-skipped-wrong-control: the operator result and durable records say the control "ran"
    And shape-report-skipped-wrong-control: the retained control steps are
      """
      [
        {"step":"acceptance.feature line 4: Then is-even: it is even","definition":"features/steps/is-even__steps.js line 5","pattern":"is-even: it is even","verdict":"stand_in_used"},
        {"step":"acceptance.feature line 7: Then is-even: it is not even","definition":"features/steps/is-even__steps.js line 6","pattern":"is-even: it is not even","verdict":"stand_in_used"}
      ]
      """
    And shape-report-skipped-wrong-control: publication still requires separate native approval
