package docmodel

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// TemmlVersion is the pinned Temml release vendored in assets/temml.min.js.
// frontend/package.json pins the same version; a test keeps them identical.
const TemmlVersion = "0.14.0"

const mathTimeout = 2 * time.Second

type mathEngine struct {
	mu      sync.Mutex
	vm      *goja.Runtime
	render  goja.Callable
	temml   goja.Value
	failed  error
	cache   map[string]string
	program *goja.Program
}

var (
	mathOnce sync.Once
	engine   = &mathEngine{cache: map[string]string{}}
)

func (e *mathEngine) init() error {
	src, err := assets.ReadFile("assets/temml.min.js")
	if err != nil {
		return err
	}
	program, err := goja.Compile("temml.min.js", string(src)+"\n;temml", true)
	if err != nil {
		return err
	}
	e.program = program
	return e.reset()
}

func (e *mathEngine) reset() error {
	vm := goja.New()
	timer := time.AfterFunc(mathTimeout*5, func() { vm.Interrupt("temml load timed out") })
	value, err := vm.RunProgram(e.program)
	timer.Stop()
	if err != nil {
		return err
	}
	obj := value.ToObject(vm)
	render, ok := goja.AssertFunction(obj.Get("renderToString"))
	if !ok {
		return errors.New("temml.renderToString is missing")
	}
	e.vm, e.render, e.temml = vm, render, obj
	return nil
}

// RenderMath converts TeX to MathML with Temml (trust off, bounded macro
// expansion, two-second limit).
func RenderMath(tex string, display bool) (string, error) {
	mathOnce.Do(func() { engine.failed = engine.init() })
	if engine.failed != nil {
		return "", fmt.Errorf("math renderer unavailable: %w", engine.failed)
	}
	if len(tex) > 4000 {
		return "", errors.New("formula is too long")
	}
	key := fmt.Sprintf("%t\x00%s", display, tex)
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if out, ok := engine.cache[key]; ok {
		return out, nil
	}
	vm := engine.vm
	opts := vm.NewObject()
	_ = opts.Set("displayMode", display)
	_ = opts.Set("trust", false)
	_ = opts.Set("maxExpand", 300)
	_ = opts.Set("throwOnError", true)
	timer := time.AfterFunc(mathTimeout, func() { vm.Interrupt("formula took too long") })
	value, err := engine.render(engine.temml, vm.ToValue(tex), opts)
	timer.Stop()
	if err != nil {
		var interrupted *goja.InterruptedError
		if errors.As(err, &interrupted) {
			vm.ClearInterrupt()
			if resetErr := engine.reset(); resetErr != nil {
				engine.failed = resetErr
			}
		}
		return "", err
	}
	out := value.String()
	if len(engine.cache) > 512 {
		engine.cache = map[string]string{}
	}
	engine.cache[key] = out
	return out, nil
}
