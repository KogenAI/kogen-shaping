Feature: Attribute a stand-in read during step-file initialization
  This feature uses a local Shape fixture with real Node and Cucumber. Both
  versions parse the same fixture JSON and reach the ordinary assertion;
  only the placement of the read and parse changes.

  Scenario: A load-time fixture read explains the skipped control
    When shape-control-module-load-read: Shape checks a fixture with the read at "load"
    Then shape-control-module-load-read: genuine readiness reaches the real assertion with false instead of true
    And shape-control-module-load-read: the operator and durable results say the control "skipped" with observations
      """
      []
      """
    And shape-control-module-load-read: the bounded skip identifies "fs.readFileSync()" at the read on line 4, not the JSON.parse on line 5
    And shape-control-module-load-read: approving still requires a separate native approval of the published hash

  Scenario: The same read in the callback is attributed to its step
    When shape-control-module-load-read: Shape checks a fixture with the read at "callback"
    Then shape-control-module-load-read: genuine readiness reaches the real assertion with false instead of true
    And shape-control-module-load-read: the operator and durable results say the control "ran" with observations
      """
      [{"step":"acceptance.feature line 3: Then is-even: the option is enabled","definition":"features/steps/is-even__steps.js line 4","pattern":"is-even: the option is enabled","verdict":"stand_in_used"}]
      """
    And shape-control-module-load-read: approving still requires a separate native approval of the published hash
    And shape-control-module-load-read: the step-authoring guidance sent by Shape says
      """
      Load fixture data inside the scenario callback that uses it, not while the step file is being loaded.
      """
