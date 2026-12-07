Feature: Shape changes against current behavioral specs
  This feature runs native Shape's package lint (the check_package tool), its submit gates and a Refine on a disposable project whose Intent declares a Quint model with the invariants Safe and Live and whose project configures one check named unit. Only the model provider is scripted. The Intent carries a Spec replay section whose entries bind each guarantee to a named path, a configured check, a trace file with the exact bytes of that file and the trace's effects. Stateless work carries no such section.

  Scenario: A fully valid source and replay passes
    When quint-spec-replay-shaping: native Shape lints the package of the "valid" case
    Then quint-spec-replay-shaping: the package lint finds no problem

  Scenario: Unaffected stateless work passes
    When quint-spec-replay-shaping: native Shape lints the package of the "stateless" case
    Then quint-spec-replay-shaping: the package lint finds no problem

  Scenario Outline: An invalid Spec replay is refused before publication
    When quint-spec-replay-shaping: native Shape lints the package of the "<case>" case
    Then quint-spec-replay-shaping: the package lint reports a problem naming "<naming>" and "Spec replay"

    Examples:
      | case                 | naming              |
      | missing-section      | model.qnt           |
      | absent-guarantee     | NoSuchGuarantee     |
      | absent-trace         | traces/absent.trace |
      | absent-check         | no-such-check       |
      | scenario-as-check    | Even numbers        |
      | duplicate-effects    | deposit             |
      | missing-effects      | safe-replay         |
      | omitted-path         | Live                |
      | duplicate-obligation | safe-replay         |
      | path-not-a-name      | traces/safe         |
      | unknown-member       | owner               |
      | invalid-mapping      | broken-replay       |

  Scenario Outline: Evidence is bound to the exact source bytes
    When quint-spec-replay-shaping: native Shape lints the package of the "<case>" case
    Then quint-spec-replay-shaping: the package lint reports a problem naming "<naming>" and "Spec replay"

    Examples:
      | case             | naming       |
      | newline-binding  | safe-replay  |
      | incomplete-reads | safe-replay  |
      | drift            | safe-replay  |

  Scenario Outline: The submit and Refine routes refuse an invalid Spec replay
    When quint-spec-replay-shaping: the "<route>" route of native Shape checks the package of the "missing-section" case
    Then quint-spec-replay-shaping: the route answer names "model.qnt" and "Spec replay"

    Examples:
      | route  |
      | submit |
      | refine |
