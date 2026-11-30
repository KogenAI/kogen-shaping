const { Given, When, Then, After } = require('@cucumber/cucumber');
const { open, exercise, observe } = require('./revise-intents-through-shape__driver/run.js');
const prefix = 'revise-intents-through-shape: ';
Given(prefix + 'the Shape fixture is ready', { timeout: 90000 }, async function () {
  this.revisionFixture = await open(process.env.KOGEN_REVISION_TEST_BINARY);
});
After(async function () { await this.revisionFixture?.close(); });
function journey(when, then, mode) {
  When(prefix + when, { timeout: 110000 }, async function () {
    this.revisionObservation = await exercise(this.revisionFixture, mode);
  });
  Then(prefix + then, function () { observe(this.revisionObservation); });
}
journey('the user answers the two pending questions in separate invocations', 'the incomplete answer makes zero calls and the next request replays the transcript with one complete answer', 'answers');
journey('the pending transcript is missing', 'Shape explains the custody fault without a model call', 'missing');
journey('the user revises a ready package and then requests a complete replacement', 'only the requested owned files survive under the same slug and the old approval cannot authorize Build', 'replace');
When(prefix + 'the user attempts a revision with {}', { timeout: 110000 }, async function (fault) {
  this.revisionObservation = await exercise(this.revisionFixture, fault);
});
Then(prefix + 'the revision is refused without changing the existing package or approval', function () { observe(this.revisionObservation); });
journey('the user requests revision while a native Build has outstanding custody', 'Shape directs the user to existing Build recovery without changing custody', 'custody');
journey('the user inspects the Shape help', 'Shape documents explicit revision and the assembled CLI has no separate Refine entry', 'help');
