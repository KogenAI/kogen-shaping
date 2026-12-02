'use strict';
const {When,Then}=require('@cucumber/cucumber');
const {run}=require('./shape-qualify-parallel-wrong-controls__driver/run');
const {judge,compare}=require('./shape-qualify-parallel-wrong-controls__driver/judge');
const p='shape-qualify-parallel-wrong-controls: ';
When(p+'the controller runs the {word} fixture',{timeout:115000},async function(mode){
 this.results={};for(const k of mode==='comparison'?['serial','pair']:[mode]){try{this.results[k]=await run(k)}catch(e){this.results[k]={error:e.message}}}
 this.attach(JSON.stringify(this.results),'application/json');
});
Then(p+'the measurements qualify the independent pair',function(){compare(this.results.serial,this.results.pair)});
Then(p+'only the failed reference started and settled',function(){judge('red',this.results.red)});
Then(p+'the completed peer and missing arm are accounted for and settled',function(){judge('deadline',this.results.deadline)});
Then(p+'the shared fixture ran serially',function(){judge('shared',this.results.shared)});
Then(p+'the limited fixture ran serially',function(){judge('limited',this.results.limited)});
