export type SparkPoint={x:number;y:number};

const nonnegative=(value:number)=>Number.isFinite(value)?Math.max(0,value):0;
export function metricMax(values:number[]):number {
 return values.reduce((max,value)=>Math.max(max,nonnegative(value)),1);
}
export function metricY(value:number,max:number,height:number,pad:number):number {
 const ratio=Math.min(1,nonnegative(value)/Math.max(1,max));
 return height-pad-ratio*(height-2*pad);
}

const clamp=(v:number,a:number,b:number)=>Math.max(Math.min(a,b),Math.min(Math.max(a,b),v));
const fmt=(n:number)=>n.toFixed(3);

// Shape-preserving cubic interpolation. At a local maximum/minimum the
// tangent is horizontal; a plateau stays flat. Every Bezier control point
// lies inside its segment's bounding box, so the entire curve stays inside.
export function boundedSparkPath(points:SparkPoint[]):string {
 if(points.length===0)return "";
 let d="M"+fmt(points[0].x)+" "+fmt(points[0].y);
 if(points.length===1)return d;
 const slopes=points.slice(1).map((p,i)=>(p.y-points[i].y)/(p.x-points[i].x));
 const tangents=points.map((_,i)=>{
  if(i===0)return slopes[0];
  if(i===points.length-1)return slopes[i-1];
  const a=slopes[i-1],b=slopes[i];
  return a===0||b===0||Math.sign(a)!==Math.sign(b)?0:2*a*b/(a+b);
 });
 for(let i=0;i<points.length-1;i++){
  const a=points[i],b=points[i+1],dx=b.x-a.x;
  if(dx<=0){d+=" L"+fmt(b.x)+" "+fmt(b.y);continue}
  let c1=clamp(a.y+tangents[i]*dx/3,a.y,b.y);
  let c2=clamp(b.y-tangents[i+1]*dx/3,a.y,b.y);
  if((b.y-a.y)*(c2-c1)<0){c1=c2=(c1+c2)/2}
  d+=" C"+fmt(a.x+dx/3)+" "+fmt(c1)+" "+fmt(b.x-dx/3)+" "+fmt(c2)+" "+fmt(b.x)+" "+fmt(b.y);
 }
 return d;
}
