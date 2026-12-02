package kotlin

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/model"
)

const symbolSample = `@file:JvmName("Shop")
package com.example.shop

import com.example.util.Strings
import com.example.util.*
import java.io.File as JFile

/** An order. */
data class Order(val id: Int, private val name: String = "x") : Base(), Comparable<Order> {
    val total: Int
        get() = id * 2

    var label: String = ""
        set(value) {
            field = value.trim()
        }

    val plain = 1

    constructor(id: Int) : this(id, "n") {
        println(id)
    }

    init {
        require(id > 0)
    }

    override fun compareTo(other: Order): Int = id - other.id

    private fun helper(): Int {
        return id
    }

    fun String.shout(times: Int = 1, vararg extra: String): String {
        return this + times + extra.size
    }

    companion object Factory {
        fun create(): Order = Order(1)
    }

    inner class Line {
        fun price() = 1
    }
}

sealed class Shape

object Registry {
    fun all() = listOf<Shape>()
}

enum class Color {
    RED, GREEN;

    fun lower() = name.lowercase()
}

interface Repo {
    fun find(id: Int): Order?

    fun save(o: Order) {
        println(o)
    }
}

typealias Orders = List<Order>

fun List<Order>.totalOf(): Int = sumOf { it.total }

private fun hidden() = 1

internal fun shared() = 2

val Order.short: String
    get() = "#$id"

private class Secret {
    fun open() = 1
}
`

func symbols(t *testing.T, src string) *model.ParsedFile {
	t.Helper()
	pf, err := New().Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(pf.ParseErrors) > 0 {
		t.Fatalf("parse errors: %+v", pf.ParseErrors)
	}
	return pf
}

func TestSymbols(t *testing.T) {
	pf := symbols(t, symbolSample)
	var got []string
	for _, s := range pf.Symbols {
		exp := ""
		if s.Exported {
			exp = " exported"
		}
		params := ""
		if s.Metrics != nil {
			params = fmt.Sprintf(" params=%d", s.Metrics.Params)
		}
		got = append(got, fmt.Sprintf("%d %s %s [%s]%s%s", s.StartLine, s.Kind, s.DisplayName(), s.Signature, exp, params))
	}
	want := []string{
		"9 type Order [data class] exported",
		"10 method Order.total [] exported params=0",
		"13 method Order.label [] exported params=0",
		"20 method Order.constructor [(id: Int)] exported params=1",
		"24 method Order.init [] params=0",
		"28 method Order.compareTo [(other: Order)] exported params=1",
		"30 method Order.helper [()] params=0",
		"34 method Order.shout [String.(times: Int = 1, vararg extra: String)] exported params=2",
		"38 type Order.Factory [companion object] exported",
		"39 method Order.Factory.create [()] exported params=0",
		"42 type Order.Line [inner class] exported",
		"43 method Order.Line.price [()] exported params=0",
		"47 type Shape [sealed class] exported",
		"49 type Registry [object] exported",
		"50 method Registry.all [()] exported params=0",
		"53 type Color [enum class] exported",
		"56 method Color.lower [()] exported params=0",
		"59 type Repo [interface] exported",
		"62 method Repo.save [(o: Order)] exported params=1",
		"67 type Orders [typealias] exported",
		"69 method List.totalOf [List<Order>.()] exported params=0",
		"71 function hidden [()] params=0",
		"73 function shared [()] exported params=0",
		"75 method Order.short [] exported params=0", // an extension property belongs to its receiver
		"78 type Secret [class]",
		"79 method Secret.open [()] params=0",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if pf.PackageName != "com.example.shop" {
		t.Errorf("package %q", pf.PackageName)
	}
	var imps []string
	for _, i := range pf.Imports {
		imps = append(imps, fmt.Sprintf("%d %s %s", i.Line, i.Path, i.Name))
	}
	if want := "4 com.example.util.Strings |5 com.example.util.* |6 java.io.File JFile"; strings.Join(imps, "|") != want {
		t.Errorf("imports %q", strings.Join(imps, "|"))
	}
}

func TestRefs(t *testing.T) {
	pf := symbols(t, `package p

import a.b.Unused

class Box(val size: Int) {
    fun area(other: Box): Int {
        val doubled = size * 2
        println("area of $doubled and ${other.size}")
        return if (other == null) 0 else helper(doubled)
    }
}
`)
	for name, want := range map[string]int{"doubled": 2, "other": 2, "size": 2, "other.size": 1, "helper": 1, "Box": 1, "Unused": 0, "area": 0, "null": 0, "println": 1} {
		if pf.Refs[name] != want {
			t.Errorf("Refs[%s] = %d, want %d", name, pf.Refs[name], want)
		}
	}
}

// K2: a name a return returns is a use; only a return's label is not.
func TestRefsReturnValue(t *testing.T) {
	pf := symbols(t, "package p\n\nobject B\n\nfun value(): Any {\n    return B\n}\n\nfun each(xs: List<Int>) {\n    xs.forEach { return@forEach }\n}\n")
	if pf.Refs["B"] != 1 || pf.Refs["forEach"] != 1 {
		t.Errorf("refs: B %d, forEach %d", pf.Refs["B"], pf.Refs["forEach"])
	}
}

func TestTestPaths(t *testing.T) {
	a := New()
	for p, want := range map[string]bool{
		"app/src/test/kotlin/a/OrderTest.kt":          true,
		"app/src/test/kotlin/a/Helpers.kt":            true,
		"app/src/androidTest/java/a/Ui.kt":            true,
		"lib/src/jvmTest/kotlin/a/X.kt":               true,
		"lib/src/commonTest/kotlin/a/X.kt":            true,
		"lib/src/testFixtures/kotlin/a/Fake.kt":       true,
		"lib/src/integrationTest/kotlin/a/X.kt":       true,
		"a/OrderTests.kt":                             true,
		"a/OrderSpec.kt":                              true,
		"app/src/main/kotlin/a/Order.kt":              false,
		"lib/src/commonMain/kotlin/a/Latest.kt":       false,
		"app/src/main/kotlin/a/Contest.kt":            false,
		"app/src/main/kotlin/testing/Fixtures.kt":     false,
		"build.gradle.kts":                            false,
		"app/src/main/kotlin/a/SpecialOrderParser.kt": false,
	} {
		if got := a.IsTestPath(p); got != want {
			t.Errorf("IsTestPath(%s) = %v", p, got)
		}
	}
}

func TestGenerated(t *testing.T) {
	pf := symbols(t, "// Code generated by protoc-gen-kotlin. DO NOT EDIT.\npackage p\n\nclass A\n")
	if !pf.Generated {
		t.Error("not generated")
	}
}

func TestParseErrorsMarkSymbols(t *testing.T) {
	pf, err := New().Parse([]byte("package p\n\nobject O { val x = 1 }\n\nfun ok() = 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(pf.ParseErrors) == 0 {
		t.Fatal("a one-line body holding a property is a known grammar gap; expected a parse error")
	}
	for _, s := range pf.Symbols {
		if s.Name == "ok" && s.InErrorRegion {
			t.Error("ok is outside the error region")
		}
	}
}

func graphOf(t *testing.T, files map[string]string, testFiles ...string) *lang.Graph {
	t.Helper()
	a := New()
	var in lang.GraphInput
	for p := range files {
		in.AllPaths = append(in.AllPaths, p)
	}
	slices.Sort(in.AllPaths)
	for _, p := range in.AllPaths {
		if !strings.HasSuffix(p, ".kt") {
			continue
		}
		pf := symbols(t, files[p])
		class := model.ClassSource
		if slices.Contains(testFiles, p) {
			class = model.ClassTest
		}
		in.Files = append(in.Files, lang.GraphFile{Path: p, Class: class, Parsed: pf})
	}
	in.ReadFile = func(p string) ([]byte, error) { return []byte(files[p]), nil }
	g, diags := a.BuildGraph(in)
	if len(diags) > 0 {
		t.Fatalf("diagnostics: %+v", diags)
	}
	return g
}

func edges(g *lang.Graph) []string {
	var out []string
	for from, tos := range g.Edges {
		for to, locs := range tos {
			out = append(out, fmt.Sprintf("%s -> %s @%s:%d", from, to, locs[0].File, locs[0].Line))
		}
	}
	slices.Sort(out)
	return out
}

func TestGraph(t *testing.T) {
	g := graphOf(t, map[string]string{
		"core/src/main/kotlin/shop/domain/Order.kt": "package shop.domain\n\nclass Order\n\nfun total() = 1\n",
		"core/src/main/kotlin/shop/domain/Rules.kt": "package shop.domain\n\nval LIMIT = 3\n",
		"core/src/main/kotlin/shop/util/Text.kt":    "package shop.util\n\nfun pad(s: String) = s\n\nobject Fmt\n",
		"app/src/main/kotlin/shop/api/Api.kt": `package shop.api

import shop.domain.Order
import shop.domain.LIMIT
import shop.util.*
import kotlin.collections.List
import kotlinx.coroutines.launch
import org.junit.*

class Api {
    fun get(o: Order) = pad("x")
}
`,
		// the same package in another directory: same-package names need no import
		"app/src/main/kotlin/shop/domain/Extra.kt": "package shop.domain\n\nfun extra(o: Order) = o\n",
		// tests are not in the graph
		"app/src/test/kotlin/shop/api/ApiTest.kt": "package shop.api\n\nimport shop.util.Fmt\n\nclass ApiTest\n",
		"settings.gradle.kts":                     "include(\":app\", \":core\")\n",
		"app/build.gradle.kts":                    "dependencies {\n    implementation(project(\":core\"))\n}\n",
		"core/build.gradle.kts":                   "plugins { kotlin(\"jvm\") }\n",
	}, "app/src/test/kotlin/shop/api/ApiTest.kt")
	// LIMIT is a top-level property, which is not a symbol: its import
	// links to every directory of shop.domain (a stated limit).
	want := []string{
		"app/src/main/kotlin/shop/api -> app/src/main/kotlin/shop/domain @app/src/main/kotlin/shop/api/Api.kt:4",
		"app/src/main/kotlin/shop/api -> core/src/main/kotlin/shop/domain @app/src/main/kotlin/shop/api/Api.kt:3",
		"app/src/main/kotlin/shop/api -> core/src/main/kotlin/shop/util @app/src/main/kotlin/shop/api/Api.kt:5",
		"app/src/main/kotlin/shop/domain -> core/src/main/kotlin/shop/domain @app/src/main/kotlin/shop/domain/Extra.kt:1",
	}
	if got := edges(g); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("edges\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var ext []string
	for e := range g.External["app/src/main/kotlin/shop/api"] {
		ext = append(ext, e)
	}
	slices.Sort(ext)
	if want := "kotlin.collections,kotlinx.coroutines,org.junit"; strings.Join(ext, ",") != want {
		t.Errorf("external %v", ext)
	}
}

// A module may depend only on the modules its build file names: core does
// not depend on app, so a same-named package in app is not linked to.
func TestGraphRespectsGradleModules(t *testing.T) {
	g := graphOf(t, map[string]string{
		"app/src/main/kotlin/shop/Main.kt":    "package shop\n\nclass Main\n",
		"core/src/main/kotlin/shop/Lib.kt":    "package shop.lib\n\nimport shop.Main\n\nclass Lib\n",
		"app/build.gradle.kts":                "dependencies { implementation(project(\":core\")) }\n",
		"core/build.gradle.kts":               "\n",
		"settings.gradle.kts":                 "include(\":app\", \":core\")\n",
		"tools/src/main/kotlin/shop/T.kt":     "package shop.tools\n\nimport shop.Main\n\nclass T\n",
		"tools/build.gradle.kts":              "dependencies { implementation(projects.app) }\n",
		"script/src/main/kotlin/shop/S.kt":    "package shop.s\n\nimport shop.lib.Lib\n\nclass S\n",
		"script/build.gradle":                 "dependencies { implementation project(path: ':core') }\n",
		"loose/src/main/kotlin/shop/Loose.kt": "package shop.loose\n\nimport shop.Main\n\nclass Loose\n",
	})
	want := []string{
		"loose/src/main/kotlin/shop -> app/src/main/kotlin/shop @loose/src/main/kotlin/shop/Loose.kt:3",
		"script/src/main/kotlin/shop -> core/src/main/kotlin/shop @script/src/main/kotlin/shop/S.kt:3",
		"tools/src/main/kotlin/shop -> app/src/main/kotlin/shop @tools/src/main/kotlin/shop/T.kt:3",
	}
	if got := edges(g); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("edges\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// K1: project references in comments, test configurations and test source
// sets are not production dependencies.
func TestGraphIgnoresTestAndCommentedProjectDeps(t *testing.T) {
	g := graphOf(t, map[string]string{
		"settings.gradle.kts":      "include(\":a\", \":b\")\n",
		"a/build.gradle.kts":       "dependencies {\n    // implementation(project(\":b\"))\n    /* api(project(\":b\")) */\n    testImplementation(project(\":b\"))\n}\n",
		"b/build.gradle.kts":       "kotlin {\n    sourceSets {\n        commonTest {\n            dependencies {\n                implementation(project(\":a\"))\n            }\n        }\n    }\n}\nval note = \"implementation(project(\\\":a\\\"))\"\n",
		"a/src/main/kotlin/p/A.kt": "package p\n\nimport q.Shared\n\nclass A(val s: Shared)\n",
		"a/src/main/kotlin/q/Q.kt": "package q\n\nclass Shared\n",
		"b/src/main/kotlin/p/B.kt": "package p\n\nimport q.Shared\n\nclass B(val s: Shared)\n",
		"b/src/main/kotlin/q/Q.kt": "package q\n\nclass Shared\n",
	})
	want := []string{
		"a/src/main/kotlin/p -> a/src/main/kotlin/q @a/src/main/kotlin/p/A.kt:3",
		"b/src/main/kotlin/p -> b/src/main/kotlin/q @b/src/main/kotlin/p/B.kt:3",
	}
	if got := edges(g); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("edges\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// K5: a nested settings file (a composite build's) does not replace the
// repository root's.
func TestGraphNestedSettings(t *testing.T) {
	g := graphOf(t, map[string]string{
		"settings.gradle.kts":       "include(\":a\", \":b\")\n",
		"tools/settings.gradle.kts": "rootProject.name = \"tools\"\n",
		"a/build.gradle.kts":        "dependencies {\n    implementation(project(\":b\"))\n}\n",
		"b/build.gradle.kts":        "\n",
		"a/src/main/kotlin/a/A.kt":  "package a\n\nimport b.B\n\nclass A(val b: B)\n",
		"b/src/main/kotlin/b/B.kt":  "package b\n\nclass B\n",
	})
	if got := edges(g); len(got) != 1 || !strings.HasPrefix(got[0], "a/src/main/kotlin/a -> b/src/main/kotlin/b") {
		t.Errorf("edges: %v", got)
	}
}

func TestExternalPackage(t *testing.T) {
	for imp, want := range map[string]string{
		"java.io.File":                "java.io",
		"java.util.Map.Entry":         "java.util",
		"kotlinx.coroutines.launch":   "kotlinx.coroutines",
		"org.junit.*":                 "org.junit",
		"kotlin.math.PI":              "kotlin.math",
		"Single":                      "Single",
		"io.kotest.matchers.shouldBe": "io.kotest.matchers",
	} {
		if got := externalPackage(imp); got != want {
			t.Errorf("externalPackage(%s) = %s, want %s", imp, got, want)
		}
	}
}

// The grammar reads a body-less annotation class after an annotation as an
// expression; the adapter still records the class.
func TestMisparsedAnnotationClass(t *testing.T) {
	pf := symbols(t, "package a\n\n@Retention(AnnotationRetention.RUNTIME)\n@Target(AnnotationTarget.CLASS)\nannotation class InvokeArg\n")
	if len(pf.Symbols) != 1 || pf.Symbols[0].Name != "InvokeArg" || pf.Symbols[0].Signature != "annotation class" {
		t.Errorf("symbols: %+v", pf.Symbols)
	}
}

func TestDetachedAnnotation(t *testing.T) {
	src := []byte("package p\n\n@Suppress(\"X\")\nfun d() = 1\n\nfun plain() = 2\n")
	tree, err := New().ParseSyntax(src)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	var got []string
	root := tree.RootNode()
	for i := uint(0); i < root.NamedChildCount(); i++ {
		if c := root.NamedChild(i); c.Kind() == "function_declaration" {
			got = append(got, fmt.Sprintf("%s %v", c.ChildByFieldName("name").Utf8Text(src), Annotated(c)))
		}
	}
	if strings.Join(got, ", ") != "d true, plain false" {
		t.Errorf("annotated: %v", got)
	}
}

func TestProjectDeps(t *testing.T) {
	src := `plugins { kotlin("multiplatform") }
dependencies {
    implementation(project(":core"))
    api project(':shared:model')
    testImplementation(project(":fixtures"))
    androidTestImplementation(project(path = ":ui-test"))
    // implementation(project(":commented"))
}
kotlin {
    sourceSets {
        val jvmTest by getting {
            dependencies {
                implementation(project(":jvm-fixtures"))
            }
        }
        jvmMain.dependencies {
            implementation(project(":jvm"))
        }
    }
}
val text = "implementation(project(\":in-a-string\"))"
`
	deps, open := projectDeps([]byte(src), ".")
	if strings.Join(deps, ",") != "core,shared/model,jvm" || open {
		t.Errorf("deps %v open %v", deps, open)
	}
}
