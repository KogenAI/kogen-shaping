'use strict';
const {When,Then}=require('@cucumber/cucumber');
const {capture,check}=require('./refine-reads-provenance-receipt__driver/run');
When('refine-reads-provenance-receipt: a valid source-bound current Shape revision reaches independent review',function(){this.receiptPacket=capture();});
Then('refine-reads-provenance-receipt: the packet preserves the exact original request, earlier answers and diagnostic correction',function(table){
 const values=Object.fromEntries(table.raw().map(([key,value])=>[key,JSON.parse(value)]));
 check(this.receiptPacket,values.request,values.answers,values.correction);
});
