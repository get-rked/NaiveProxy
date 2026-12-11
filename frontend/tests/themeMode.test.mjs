import test from "node:test";
import assert from "node:assert/strict";
import {parseThemeMode,resolveTheme} from "../src/app/themeMode.ts";
test("theme preferences accept only the three supported modes",()=>{for(const mode of ["light","dark","system"])assert.equal(parseThemeMode(mode),mode);for(const invalid of [null,undefined,"","invalid",42])assert.equal(parseThemeMode(invalid),"light")});
test("manual themes override the device preference",()=>{for(const systemDark of [false,true]){assert.equal(resolveTheme("light",systemDark),"light");assert.equal(resolveTheme("dark",systemDark),"dark")}});
test("system theme follows the device preference",()=>{assert.equal(resolveTheme("system",false),"light");assert.equal(resolveTheme("system",true),"dark")});
