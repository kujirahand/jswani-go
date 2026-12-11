//go:build !quickjs_jit || android || ios || !((linux && amd64) || (windows && amd64) || (darwin && arm64) || (linux && arm64))

package compare

// quickjsJITSupported reports whether this build can actually run
// go-quickjs's JIT (mirrors the build condition of
// github.com/go-quickjs/go-quickjs/internal/jit). In unsupported
// builds quickjs.WithJIT silently falls back to the interpreter.
const quickjsJITSupported = false
