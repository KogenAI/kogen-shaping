Feature: Local check time is not charged to the shaping
  This feature observes Shape's charged time, budget stop and wall-clock ceiling with fake clocks and scripted checks. The observer is supplied; the Build changes only the time accounting.

  Background:
    Given shape-budget-excludes-local-check-time: the supplied charged time observer is available
    When shape-budget-excludes-local-check-time: the scripted accounts and the scripted shaping run

  Scenario: A static check of 120 seconds and a readiness observation of 300 seconds started together are not charged
    Then shape-budget-excludes-local-check-time: the "union_together" observation equals
      """
      {"elapsed_ms":400000,"local_uncharged_ms":300000,"static_uncharged_ms":0}
      """

  Scenario: A static check starting 200 seconds after the readiness observation and ending 20 seconds after it counts the union
    Then shape-budget-excludes-local-check-time: the "union_staggered" observation equals
      """
      {"elapsed_ms":420000,"local_uncharged_ms":320000,"static_uncharged_ms":0}
      """

  Scenario: A decision check of 60 seconds alone stays charged
    Then shape-budget-excludes-local-check-time: the "union_decision_only" observation equals
      """
      {"elapsed_ms":160000,"local_uncharged_ms":0,"static_uncharged_ms":0}
      """

  Scenario: Three rounds of 100 seconds with a readiness observation of 400 seconds reach a wall clock of 1500 seconds
    Then shape-budget-excludes-local-check-time: the "union_three_readiness" observation equals
      """
      {"elapsed_ms":1500000,"local_uncharged_ms":1200000,"static_uncharged_ms":0}
      """

  Scenario: A real scripted Shape run shows the charged line after a request of 100 seconds and a static check of 120 seconds
    Then shape-budget-excludes-local-check-time: the "static_alone" observation equals
      """
      {"exit":0,"requests":2,"time_lines":["Time: 0 min elapsed, 15 min remaining of the 15-minute shaping budget.","Time: 1 min 40 s elapsed, 13 min 20 s remaining of the 15-minute shaping budget."],"local_uncharged_ms":120000}
      """

  Scenario: Three scripted rounds of 100 seconds and 400 seconds of local work still make a fourth request
    Then shape-budget-excludes-local-check-time: the "three_rounds" observation equals
      """
      {"exit":0,"requests":4,"request_starts_s":[0,500,1000,1500],"time_lines":["Time: 0 min elapsed, 15 min remaining of the 15-minute shaping budget.","Time: 1 min 40 s elapsed, 13 min 20 s remaining of the 15-minute shaping budget.","Time: 3 min 20 s elapsed, 11 min 40 s remaining of the 15-minute shaping budget.","Time: 5 min elapsed, 10 min remaining of the 15-minute shaping budget."],"budget_seconds":900,"local_uncharged_ms":1200000}
      """

  Scenario: No provider request starts at or after the 2700 second wall-clock ceiling
    Then shape-budget-excludes-local-check-time: the "ceiling" observation equals
      """
      {"exit":1,"requests":3,"request_starts_s":[0,1300,2600],"class":"shape","reason":"invalid_output","ceiling_detail":true,"budget_detail":false}
      """

  Scenario: A shaping with no local work ends with the budget outcome after three rounds of 200 seconds
    Then shape-budget-excludes-local-check-time: the "no_local_work" observation equals
      """
      {"exit":1,"requests":3,"request_starts_s":[0,350,700],"time_lines":["Time: 0 min elapsed, 15 min remaining of the 15-minute shaping budget.","Time: 5 min 50 s elapsed, 9 min 10 s remaining of the 15-minute shaping budget.","Time: 11 min 40 s elapsed, 3 min 20 s remaining of the 15-minute shaping budget."],"class":"shape","reason":"invalid_output","ceiling_detail":false,"budget_detail":true,"local_uncharged_ms":0}
      """
