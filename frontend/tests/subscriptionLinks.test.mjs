import test from "node:test";
import assert from "node:assert/strict";
import QRCode from "qrcode";
import {singBoxProfileLinks,subscriptionPayload,commonSubscriptionLink} from "../src/features/users/subscriptionLinks.ts";

const subscription="https://proxy.example.com:8443/secret-base/sub/"+ "a".repeat(43);
const bundle={naive_link:"naive+https://alice:dummy-password@proxy.example.com:8443",shadowrocket_link:"http2://YWxpY2U6ZHVtbXktcGFzc3dvcmQ@proxy.example.com:8443"};
test("sing-box QR is a single official remote profile import URL",async()=>{
 const payload=subscriptionPayload("sing-box",subscription,"alice",bundle);
 assert.doesNotMatch(payload,/[\x00-\x20\x7f]/);
 assert.ok(!payload.includes(bundle.naive_link)&&!payload.includes(bundle.shadowrocket_link));
 const uri=new URL(payload);
 assert.equal(uri.protocol,"sing-box:");
 assert.equal(uri.hostname,"import-remote-profile");
 assert.equal(decodeURIComponent(uri.hash.slice(1)),"NaiveProxy - alice");
 assert.equal(uri.searchParams.get("url"),subscription+"?format=sing-box");
 assert.equal(payload,singBoxProfileLinks(subscription,"alice").importURL);
 assert.match(await QRCode.toDataURL(payload,{width:320,margin:4,errorCorrectionLevel:"M"}),/^data:image\/png;base64,/);
});
test("profile URL encodes query values and username without breaking the import link",()=>{
 const src=subscription+"?format=uri&x=a%26b#ignored";
 const links=singBoxProfileLinks(src,"Имя & #");
 const parsed=new URL(links.importURL);
 const profile=new URL(parsed.searchParams.get("url"));
 assert.equal(profile.searchParams.get("x"),"a&b");
 assert.deepEqual(profile.searchParams.getAll("format"),["sing-box"]);
 assert.equal(profile.hash,"");
 assert.equal(decodeURIComponent(parsed.hash.slice(1)),"NaiveProxy - Имя & #");
});
test("each format has exactly one payload and the list URL is unchanged",()=>{
 assert.equal(subscriptionPayload("naive",subscription,"alice",bundle),bundle.naive_link);
 assert.equal(subscriptionPayload("shadowrocket",subscription,"alice",bundle),bundle.shadowrocket_link);
 assert.equal(subscriptionPayload("uri",subscription,"alice",bundle),subscription);
 assert.equal(subscriptionPayload("sing-box","","alice"),"");
 assert.equal(subscriptionPayload("naive",subscription,"alice"),"");
 assert.throws(()=>singBoxProfileLinks("javascript:alert(1)","alice"));
});

test("common QR contains one HTTPS URL with a nested explicit sing-box profile",async()=>{
 const payload=commonSubscriptionLink(subscription,"Имя & #");
 assert.doesNotMatch(payload,/[\x00-\x20\x7f]/);
 const uri=new URL(payload);
 assert.equal(uri.protocol,"https:");
 assert.equal(uri.pathname,new URL(subscription).pathname);
 assert.equal(uri.searchParams.get("format"),"auto");
 assert.equal(uri.searchParams.get("url"),subscription+"?format=sing-box");
 assert.equal(decodeURIComponent(uri.hash.slice(1)),"NaiveProxy - Имя & #");
 assert.equal(commonSubscriptionLink("","alice"),"");
 assert.match(await QRCode.toDataURL(payload,{width:320,margin:4,errorCorrectionLevel:"M"}),/^data:image\/png;base64,/);
});
