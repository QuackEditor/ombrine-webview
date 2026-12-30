package webapi_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	jsrt "browser/js"
	"browser/webapi"
	"browser/webapi/webapitest"
)

// BenchmarkJetStreamWasm runs individual JetStream 3.0 workloads with their
// upstream JS glue. See wasm/TODO.md for setup. This measures warm iterations,
// not JetStream scores. Keep compilation and verification out of the timer.
func BenchmarkJetStreamWasm(b *testing.B) {
	root := os.Getenv("JETSTREAM_DIR")
	if root == "" {
		b.Skip("JETSTREAM_DIR not set")
	}
	for _, tc := range []struct {
		name    string
		scripts []string
		preload map[string]string
	}{
		{
			name:    "zlib",
			scripts: []string{"wasm/zlib/build/zlib.js", "wasm/zlib/benchmark.js"},
			preload: map[string]string{"wasmBinary": "wasm/zlib/build/zlib.wasm"},
		},
		{
			name:    "sqlite3",
			scripts: []string{"sqlite3/benchmark.js", "sqlite3/build/jswasm/speedtest1.js"},
			preload: map[string]string{"wasmBinary": "sqlite3/build/jswasm/speedtest1.wasm"},
		},
		{
			name:    "Kotlin-compose",
			scripts: []string{"Kotlin-compose/benchmark.js"},
			preload: map[string]string{
				"skikoJsModule":              "Kotlin-compose/build/skiko.mjs",
				"skikoWasmBinary":            "Kotlin-compose/build/skiko.wasm",
				"composeJsModule":            "Kotlin-compose/build/compose-benchmarks-benchmarks.uninstantiated.mjs",
				"composeWasmBinary":          "Kotlin-compose/build/compose-benchmarks-benchmarks.wasm",
				"inputImageCompose":          "Kotlin-compose/build/compose-multiplatform.png",
				"inputImageCat":              "Kotlin-compose/build/example1_cat.jpg",
				"inputImageComposeCommunity": "Kotlin-compose/build/example1_compose-community-primary.png",
				"inputFontItalic":            "Kotlin-compose/build/jetbrainsmono_italic.ttf",
				"inputFontRegular":           "Kotlin-compose/build/jetbrainsmono_regular.ttf",
			},
		},
	} {
		b.Run(tc.name, func(b *testing.B) {
			read := func(name string) []byte {
				data, err := os.ReadFile(filepath.Join(root, name))
				if err != nil {
					b.Fatal(err)
				}
				return data
			}
			// A Compose iteration can exceed the normal test window's five seconds.
			e := webapitest.New(b, "<!doctype html><body></body>", webapitest.Options{
				Window: webapi.Options{TimeLimit: 2 * time.Minute},
			})
			rt := e.W.Runtime()
			e.Eval(`
				var Module = {}, print = () => {}, JetStream = {
				    preload: {}, getBinary: async data => data, dynamicImport: url => import(url)
				};`)
			for _, key := range slices.Sorted(maps.Keys(tc.preload)) {
				path := tc.preload[key]
				// Match JetStream 3.0's getBinary, which returns an Int8Array.
				rt.Global().Set(rt, "asset", rt.NewTypedArray(jsrt.TypedInt8, read(path)).Value())
				if strings.HasSuffix(path, ".mjs") {
					e.Eval(`asset = URL.createObjectURL(new Blob([asset], {type: "text/javascript"}))`)
				}
				e.Eval(fmt.Sprintf("JetStream.preload[%q] = asset", key))
			}
			for _, path := range tc.scripts {
				if err := e.EvalErr(string(read(path))); err != nil {
					b.Fatalf("%s: %v", path, err)
				}
			}
			e.Eval(`
				var bench = new Benchmark(), statusJet;
				function runJet(p) {
				    statusJet = null;
				    Promise.resolve(p).then(() => statusJet = true, err => statusJet = String(err) + " " + err?.stack);
				}`)
			await := func(expr string) {
				e.Eval("runJet(" + expr + ")")
				if !e.WaitJS(3*time.Minute, "statusJet !== null") {
					b.Fatalf("%s timed out", expr)
				}
				if !e.Eval("statusJet === true").BoolValue() {
					b.Fatalf("%s: %s", expr, e.String("statusJet"))
				}
			}
			await("bench.init()")
			e.Log = nil
			validate := func() {
				if tc.name == "zlib" {
					e.Eval("bench.validate()")
				}
				if tc.name == "sqlite3" {
					complete := false
					for _, entry := range e.Log {
						if strings.Contains(entry.Text, "TOTAL...") {
							complete = true
						}
					}
					if !complete {
						b.Fatal("SQLite speedtest did not finish")
					}
					e.Log = nil
				}
			}
			await("bench.runIteration()")
			validate()
			for b.Loop() {
				await("bench.runIteration()")
				b.StopTimer()
				validate()
				b.StartTimer()
			}
		})
	}
}
