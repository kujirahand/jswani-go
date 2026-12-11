package tests

import "testing"

const asyncProtoLib = `
var AFP = Object.getPrototypeOf(async function(){});
var AF = AFP.constructor;
var GF = Object.getPrototypeOf(function*(){}).constructor;
var AGF = Object.getPrototypeOf(async function*(){}).constructor;
`

func TestAsyncMethodPrototype(t *testing.T) {
	expectLog(t, asyncProtoLib+`
var o = { async om(){} };
log.push(Object.getPrototypeOf(o.om) === AFP);
class C { async im(){} static async sm(){} }
log.push(Object.getPrototypeOf(C.prototype.im) === AFP);
log.push(Object.getPrototypeOf(C.sm) === AFP);
var k = "comp";
var oc = { async [k + "uted"](){} };
log.push(Object.getPrototypeOf(oc.computed) === AFP);
class D { static async [k](){} async [k + "2"](){} }
log.push(Object.getPrototypeOf(D[k]) === AFP);
log.push(Object.getPrototypeOf(D.prototype.comp2) === AFP);
`, "true", "true", "true", "true", "true", "true")
}

func TestAsyncMethodInstanceOfFunction(t *testing.T) {
	expectLog(t, asyncProtoLib+`
var o = { async om(){} };
log.push(o.om instanceof Function);
log.push(o.om instanceof AF);
`, "true", "true")
}

func TestAsyncFunctionPrototypeRegressionGuards(t *testing.T) {
	expectLog(t, asyncProtoLib+`
async function decl(){}
var arrow = async () => {};
log.push(Object.getPrototypeOf(decl) === AFP);
log.push(Object.getPrototypeOf(arrow) === AFP);
`, "true", "true")
}

func TestAsyncMethodBoundAndDynamicPrototype(t *testing.T) {
	// A bound function inherits the target's [[Prototype]], and a function
	// created through the AsyncFunction constructor gets %AsyncFunction.prototype%.
	expectLog(t, asyncProtoLib+`
var o = { async om(){} };
log.push(Object.getPrototypeOf(o.om.bind(null)) === AFP);
var f = AF("return 1");
log.push(Object.getPrototypeOf(f) === AFP);
`, "true", "true")
}

func TestFunctionConstructorsPrototype(t *testing.T) {
	expectLog(t, asyncProtoLib+`
log.push(Object.getPrototypeOf(AF) === Function);
log.push(Object.getPrototypeOf(GF) === Function);
log.push(Object.getPrototypeOf(AGF) === Function);
`, "true", "true", "true")
}
