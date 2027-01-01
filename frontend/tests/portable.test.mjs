import test from "node:test";
import assert from "node:assert/strict";
import {pack,unpack} from "../src/shared/portable.ts";
const rows=[{username:"alice",password:"example123456",disabled:true,traffic_limit_bytes:1000,expires_at:"",outbound:"direct"}];
const phrase="independent test passphrase";
test("portable account archives reject tampering and other passphrases",async()=>{
 const file=await pack(rows,phrase);
 assert.deepEqual(await unpack(file.buffer,phrase),rows);
 assert.equal(new TextDecoder().decode(file).includes(rows[0].password),false);
 await assert.rejects(unpack(file.buffer,phrase+"!"));
 file[file.length-1]^=1;
 await assert.rejects(unpack(file.buffer,phrase));
 await assert.rejects(pack(rows,"too short"));
 await assert.rejects(pack([...rows,...rows],phrase));
});
