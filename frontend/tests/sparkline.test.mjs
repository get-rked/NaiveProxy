import test from "node:test";
import assert from "node:assert/strict";
import {boundedSparkPath,metricMax,metricY} from "../src/features/overview/sparkline.ts";

test("zero baseline, spike, plateaus and alternating peaks remain in bounds",()=>{
 for(const values of [[0,100,0,0,0,2,0],[0,0,0],[100,0,100,0,100],[0,3,7,10],[10,7,3,0],[0,1e9,1,0],[0,10]]){
  const max=metricMax(values);
  const pts=values.map((v,i)=>({x:3+i*8,y:metricY(v,max,92,3)}));
  const path=boundedSparkPath(pts);
  assert.ok(path.startsWith("M"));
  const segments=[...path.matchAll(/ C([\d.\-]+) ([\d.\-]+) ([\d.\-]+) ([\d.\-]+) ([\d.\-]+) ([\d.\-]+)/g)];
  assert.equal(segments.length,pts.length-1);
  segments.forEach((m,i)=>{
   const [x1,y1,x2,y2,x3,y3]=m.slice(1).map(Number);
   const a=pts[i],b=pts[i+1],lo=Math.min(a.y,b.y)-0.001,hi=Math.max(a.y,b.y)+0.001;
   assert.ok(x1>=a.x&&x2>=x1&&x3===b.x);
   for(const y of [y1,y2,y3])assert.ok(y>=lo&&y<=hi&&y>=3&&y<=89,path);
   assert.ok(Math.abs(y3-b.y)<0.001);
   if(a.y===b.y)assert.ok(Math.abs(y1-a.y)<0.001&&Math.abs(y2-a.y)<0.001);
  });
 }
});
test("invalid and negative metrics are clamped to zero",()=>{
 const max=metricMax([NaN,Infinity,-5,25]);
 assert.equal(max,25);
 for(const value of [NaN,Infinity,-5,0])assert.equal(metricY(value,max,92,3),89);
 assert.equal(metricY(25,max,92,3),3);
 assert.equal(boundedSparkPath([]),"");
 assert.equal(boundedSparkPath([{x:3,y:89}]),"M3.000 89.000");
});
