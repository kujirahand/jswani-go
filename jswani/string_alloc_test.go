package jswani

import "testing"

func TestStringReplacementChunks(t *testing.T) {
	testScript(`
 const src = "abac".repeat(5000);
 const replaced = src.replace(/a(?<tail>b)?/g, "<$<tail>>");
 let calls = 0;
 const actual = src.replace(/a(b)?/g, (match, tail, offset, input) => {
   if (input !== src || offset !== calls * 2 ||
       tail !== (calls % 2 ? undefined : "b")) throw Error("capture mismatch");
   calls++;
   return tail || "x";
 });
 replaced === "<b><>c".repeat(5000) &&
 actual === "bxc".repeat(5000) && calls === 10000 &&
 src.replace(/a/g, "") === "bc".repeat(5000) &&
 src.replace(/a/g, "xx") === "xxbxxc".repeat(5000) &&
 src.replace(/a/g, "$$") === "$b$c".repeat(5000) &&
 "abc".replace(/(?:)/g,"-") === "-a-b-c-" &&
 "abc".replaceAll("",":") === ":a:b:c:" &&
 "aaabaaa".replace(/a/gy, "x") === "xxxbaaa" &&
 "abc".replace(/z/g, "x") === "abc";
 `, valueTrue, t)
}

func TestStringAllocationUnicode(t *testing.T) {
	testScript(`
 const s = "日😀本\uD800x\uDC00".repeat(5000);
 const halves = s.match(/[\uD800-\uDFFF]/g);
 const joined = "日".concat("\uD83D","\uDE00","本","\uD800","x","\uDC00");
 joined.repeat(5000) === s &&
 halves.length === 20000 && halves.join("") === "😀\uD800\uDC00".repeat(5000) &&
 s.replace(/x/g, "語") === "日😀本\uD800語\uDC00".repeat(5000) &&
 "a".concat("b","c","d","e","f","g","h","i") === "abcdefghi" &&
 "aa".replace(/a/g,"日") === "日日";
 `, valueTrue, t)
}
