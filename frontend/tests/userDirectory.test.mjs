import test from "node:test";
import assert from "node:assert/strict";
import {filterUsers,summarizeUsers} from "../src/features/users/userDirectory.ts";
const users=[{username:"Alpha",online:true,disabled:false,active_devices:2},{username:"beta",online:false,disabled:false,active_devices:0},{username:"Gamma",online:false,disabled:true,active_devices:0}];
test("directory filters preserve the source and match case-insensitive search",()=>{assert.deepEqual(filterUsers(users," ALP ","all"),[users[0]]);assert.deepEqual(filterUsers(users,"","online"),[users[0]]);assert.deepEqual(filterUsers(users,"","offline"),users.slice(1));assert.deepEqual(filterUsers(users,"","disabled"),[users[2]]);assert.deepEqual(filterUsers(users,"alpha","disabled"),[]);assert.equal(users.length,3)});
test("directory summaries count active devices rather than sessions",()=>{assert.deepEqual(summarizeUsers(users),{total:3,online:1,enabled:2,devices:2});assert.deepEqual(summarizeUsers([]),{total:0,online:0,enabled:0,devices:0})});
