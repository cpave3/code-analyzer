package kotlin

import (
	"strings"
	"testing"

	lkt "github.com/cameron/code-evaluator/internal/lang/kotlin"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
)

func check(t *testing.T, rule string, files map[string]string, want ...string) {
	t.Helper()
	got := rulestest.Summary(rulestest.Run(t, lkt.New(), Register, rule, files))
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s got\n%s\nwant\n%s", rule, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestUnusedImport(t *testing.T) {
	check(t, catalog.UnusedImport, map[string]string{
		"src/main/kotlin/a/A.kt": `package a

import java.io.File
import java.time.Instant
import kotlin.math.max as biggest
import kotlin.math.min as smallest
import kotlinx.coroutines.*
import a.b.getValue
import a.b.Linked
import a.b.Templated

/** See [Linked]. */
class A {
    val f: File? = null
    val n = biggest(1, 2)
    val s = "$Templated"
}
`,
	},
		"gate src/main/kotlin/a/A.kt:4 import java.time.Instant is never used in the file",
		"gate src/main/kotlin/a/A.kt:6 import kotlin.math.min as smallest is never used in the file",
	)
}

func TestUnusedVariable(t *testing.T) {
	check(t, catalog.UnusedVariable, map[string]string{
		"A.kt": `package a

fun f(xs: List<Int>): Int {
    val unused = 1
    val used = 2
    val shown = 3
    val _ignored = 4
    val (a, b) = Pair(1, 2)
    for (x in xs) {
        println(x)
    }
    println("shown: $shown")
    return used
}

class C {
    val total: Int
        get() {
            val tmp = 5
            return 1
        }
}
`,
	},
		"gate A.kt:4 local variable unused is declared and never used",
		"gate A.kt:19 local variable tmp is declared and never used",
	)
}

func TestUnreachable(t *testing.T) {
	check(t, catalog.UnreachableCode, map[string]string{
		"A.kt": `package a

fun f(x: Int): Int {
    if (x > 0) {
        return 1
        println("never")
    }
    for (i in 0..x) {
        if (i == 2) {
            continue
            println(i)
        }
        if (i == 3) {
            break
        }
    }
    listOf(1).forEach {
        return@forEach
        println(it)
    }
    throw IllegalStateException("x")
    fun local() = 1
}

fun g(x: Int?): Int {
    val y = x ?: return 0
    return y
}
`,
	},
		"gate A.kt:6 unreachable: `println(\"never\")` follows `return 1`",
		"gate A.kt:11 unreachable: `println(i)` follows `continue`",
		"gate A.kt:19 unreachable: `println(it)` follows `return@forEach`",
	)
}

func TestUnusedPrivateAndInternal(t *testing.T) {
	files := map[string]string{
		"src/main/kotlin/a/A.kt": `package a

class A {
    private fun unused() = 1

    private fun used() = 2

    private operator fun plus(o: A) = this

    @Suppress("unused")
    private fun annotated() = 3

    fun run() = used()
}

private fun topUnused() = 4

internal fun internalUnused() = 5

internal fun internalUsed() = 6

fun publicUnused() = 7
`,
		"src/main/kotlin/a/B.kt": "package a\n\nfun b() = internalUsed()\n",
	}
	check(t, catalog.UnusedPrivateFunction, files,
		"gate src/main/kotlin/a/A.kt:4 private function A.unused is never referenced (name-based, across the repository's Kotlin)",
		"gate src/main/kotlin/a/A.kt:16 private function topUnused is never referenced (name-based, across the repository's Kotlin)",
	)
	check(t, catalog.UnusedExport, files,
		"advisory src/main/kotlin/a/A.kt:18 internal function internalUnused is not referenced anywhere in the repository (name-based)",
	)
}

func TestEmptyHandlerAndErrorToSuccess(t *testing.T) {
	files := map[string]string{
		"A.kt": `package a

fun f(): Int? {
    try {
        risky()
    } catch (e: Exception) {
    }
    try {
        risky()
    } catch (e: Exception) {
        // best effort
    }
    runCatching {
        risky()
    }
    val kept = runCatching {
        risky()
    }
    val n = try {
        risky()
    } catch (e: Exception) {
        null
    }
    val m = runCatching { risky() }.getOrNull()
    val d = runCatching { risky() }.getOrDefault(0)
    val e = runCatching { risky() }.getOrElse { 1 }
    val g = runCatching { risky() }.getOrElse { err -> fallback(err) }
    try {
        risky()
    } catch (e: Exception) {
        return null
    }
    try {
        return risky()
    } catch (e: Exception) {
        throw IllegalStateException(e)
    }
}

fun risky(): Int = 1

fun fallback(e: Throwable): Int = 0
`,
	}
	check(t, catalog.EmptyHandler, files,
		"gate A.kt:6 empty catch block discards the exception",
		"advisory A.kt:10 empty catch block discards the exception (the block holds only a comment)",
		"gate A.kt:13 the result of runCatching { } is dropped: every exception the block throws is discarded",
	)
	check(t, catalog.ErrorToSuccess, files,
		"advisory A.kt:21 catch block only does `null`: the failure becomes an ordinary value and the exception is not used",
		"advisory A.kt:24 runCatching { }.getOrNull turns every failure into a fallback value without using the exception",
		"advisory A.kt:25 runCatching { }.getOrDefault turns every failure into a fallback value without using the exception",
		"advisory A.kt:26 runCatching { }.getOrElse turns every failure into a fallback value without using the exception",
		"advisory A.kt:30 catch block only does `return null`: the failure becomes an ordinary value and the exception is not used",
	)
}

func TestLogAndContinue(t *testing.T) {
	check(t, catalog.LogAndContinue, map[string]string{
		"A.kt": `package a

class A(private val log: Logger) {
    fun load(): Int {
        var n = 0
        try {
            n = parse()
        } catch (e: Exception) {
            log.error("parse", e)
        }
        return n
    }

    fun count(): Int {
        try {
            return parse()
        } catch (e: Exception) {
            println(e)
            return 0
        }
    }

    fun value(): Int? = try {
        parse()
    } catch (e: Exception) {
        e.printStackTrace()
        null
    }

    fun rethrow(): Int {
        try {
            return parse()
        } catch (e: Exception) {
            log.error("parse", e)
            throw e
        }
    }

    fun saved(): Boolean {
        try {
            parse()
            return true
        } catch (e: Exception) {
            Log.e("A", "parse", e)
            return false
        }
    }

    fun last() {
        try {
            parse()
        } catch (e: Exception) {
            println(e)
        }
    }

    fun chained() {
        runCatching { parse() }.onFailure { logger.warn("parse", it) }
        println("after")
    }

    fun parse(): Int = 1
}
`,
	},
		"advisory A.kt:8 the catch block only logs: the error is logged and execution continues as if the try block succeeded. Rethrow, return or handle the error",
		"advisory A.kt:17 the catch block only logs: the error is logged and a constant (`0`) is returned as if the try block succeeded. Rethrow, return or handle the error",
		"advisory A.kt:25 the catch block only logs: the error is logged and a constant (`null`) is used as the try's value as if the try block succeeded. Rethrow, return or handle the error",
		"advisory A.kt:58 runCatching { }.onFailure only logs: the error is logged and execution continues as if the block succeeded. Rethrow, return or handle the error",
	)
}

func TestStubBody(t *testing.T) {
	check(t, catalog.StubBody, map[string]string{
		"src/main/kotlin/A.kt": `package a

fun todo(): Int = TODO()

fun todoMessage(): Int {
    TODO("later")
}

fun notImplemented(): Int {
    throw NotImplementedError()
}

fun errorCall(): Int = error("not implemented yet")

fun comment() {
    // TODO: write this
}

fun unsupported(): Int {
    throw UnsupportedOperationException("read-only")
}

fun real(): Int {
    return 1
}
`,
		"src/test/kotlin/ATest.kt": "package a\n\nfun later(): Int = TODO()\n",
	},
		"advisory src/main/kotlin/A.kt:3 `todo` is a stub: its whole body is `TODO()`. Implement it, or remove it and its callers",
		"advisory src/main/kotlin/A.kt:5 `todoMessage` is a stub: its whole body is `TODO(\"later\")`. Implement it, or remove it and its callers",
		"advisory src/main/kotlin/A.kt:9 `notImplemented` is a stub: its whole body is `throw NotImplementedError()`. Implement it, or remove it and its callers",
		"advisory src/main/kotlin/A.kt:13 `errorCall` is a stub: its whole body is `error(\"not implemented yet\")`. Implement it, or remove it and its callers",
		"advisory src/main/kotlin/A.kt:15 `comment` is a stub: its whole body is only a TODO comment. Implement it, or remove it and its callers",
	)
}

func TestTautological(t *testing.T) {
	check(t, catalog.TautologicalAssertion, map[string]string{
		"src/test/kotlin/ATest.kt": `package a

class ATest {
    @Test
    fun t() {
        val x = 1
        assertEquals(x, x)
        assertEquals(1, 1)
        assertEquals("msg", x, x)
        assertEquals(x, compute())
        assertEquals(compute(), compute())
        assertTrue(true)
        assertFalse(x > 0)
        assertThat(x).isEqualTo(x)
        assertThat(x, equalTo(x))
        x shouldBe x
        x shouldBe 1
        x.shouldBe(x)
    }
}
`,
		"src/main/kotlin/A.kt": "package a\n\nfun f() = assertEquals(1, 1)\n",
	},
		"gate src/test/kotlin/ATest.kt:7 `assertEquals(x, x)` compares x with itself and cannot fail",
		"gate src/test/kotlin/ATest.kt:8 `assertEquals(1, 1)` compares two literals and cannot fail",
		"gate src/test/kotlin/ATest.kt:9 `assertEquals(\"msg\", x, x)` compares x with itself and cannot fail",
		"gate src/test/kotlin/ATest.kt:12 `assertTrue(true)` asserts a constant and cannot fail",
		"gate src/test/kotlin/ATest.kt:14 `assertThat(x).isEqualTo(x)` compares x with itself and cannot fail",
		"gate src/test/kotlin/ATest.kt:15 `assertThat(x, equalTo(x))` compares x with itself and cannot fail",
		"gate src/test/kotlin/ATest.kt:16 `x shouldBe x` compares x with itself and cannot fail",
		"gate src/test/kotlin/ATest.kt:18 `x.shouldBe(x)` compares x with itself and cannot fail",
	)
}

func TestLostAsync(t *testing.T) {
	check(t, catalog.LostAsyncAssertion, map[string]string{
		"src/test/kotlin/ATest.kt": `package a

class ATest {
    @Test
    fun t() {
        thread {
            assertEquals(1, compute())
        }
        GlobalScope.launch {
            compute() shouldBe 1
        }
        runBlocking {
            launch {
                assertEquals(1, compute())
            }
        }
        assertEquals(1, compute())
    }
}
`,
	},
		"gate src/test/kotlin/ATest.kt:7 `assertEquals(1, compute())` runs inside `thread { }`, on another thread: its failure does not fail the test",
		"gate src/test/kotlin/ATest.kt:10 `compute() shouldBe 1` runs inside `GlobalScope.launch { }`, on another thread: its failure does not fail the test",
	)
}

func TestUndeclaredKey(t *testing.T) {
	files := map[string]string{
		"src/main/kotlin/A.kt": `package a

import java.lang.System.getenv

val host = System.getenv("HOST")
val port = System.getenv("PORT")
val user = getenv("USER")
val built = System.getenv("X_$host")
val prop = System.getProperty("user.home")
`,
		"src/test/kotlin/ATest.kt": "package a\n\nval t = System.getenv(\"TEST_ONLY\")\n",
		".env.example":             "HOST=localhost\n",
	}
	ctx := rulestest.Check(t, lkt.New(), Register, catalog.UndeclaredKey, files, configWith(t, ".env.example"))
	got := rulestest.Summary(ctx.Findings())
	want := []string{
		"advisory src/main/kotlin/A.kt:6 reads the configuration key PORT, which .env.example does not declare",
		"advisory src/main/kotlin/A.kt:7 reads the configuration key USER, which .env.example does not declare",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestUnresolvedImport(t *testing.T) {
	check(t, catalog.UnresolvedImport, map[string]string{
		"core/src/main/kotlin/shop/domain/Order.kt": "package shop.domain\n\nclass Order\n\nconst val LIMIT = 3\n\nfun total() = 1\n",
		"app/src/main/kotlin/shop/api/Api.kt": `package shop.api

import shop.domain.Order
import shop.domain.Order.Line
import shop.domain.LIMIT
import shop.domain.total
import shop.domain.Invoice
import shop.domain.missingFun
import shop.domain.R
import shop.domain.LegacyDao
import shop.other.Thing
import kotlin.collections.List
import shop.domain.*

class Api
`,
		"app/src/main/java/shop/domain/LegacyDao.java": "package shop.domain;\nclass LegacyDao {}\n",
	},
		"gate app/src/main/kotlin/shop/api/Api.kt:7 import shop.domain.Invoice: package shop.domain is in the repository but declares no Invoice (no Kotlin file of it declares it at top level, and no .java file at that path)",
		"gate app/src/main/kotlin/shop/api/Api.kt:8 import shop.domain.missingFun: package shop.domain is in the repository but declares no missingFun (no Kotlin file of it declares it at top level, and no .java file at that path)",
	)
}

func TestEmptyCatchNamedUnderscore(t *testing.T) {
	check(t, catalog.EmptyHandler, map[string]string{
		"A.kt": "package a\n\nfun f(): Int? {\n    try {\n        return g()\n    } catch (_: IllegalStateException) {\n    }\n    return null\n}\n\nfun g() = 1\n",
	}, "advisory A.kt:6 empty catch block discards the exception (it is named _: ignored on purpose)")
}

func TestLogAndContinueWithFinally(t *testing.T) {
	check(t, catalog.LogAndContinue, map[string]string{
		"A.kt": "package a\n\nfun f(c: java.io.Closeable): Int {\n    try {\n        c.close()\n    } catch (e: Exception) {\n        println(e)\n    } finally {\n        println(\"done\")\n    }\n    return 1\n}\n",
	})
}

// A package with a file the rules could not read (a syntax error) may
// declare the imported name there: its imports are not judged.
func TestUnresolvedImportUnreadPackage(t *testing.T) {
	files := map[string]string{
		"a/Use.kt":   "package a\n\nimport b.Missing\nimport b.Known\n\nfun f(k: Known, m: Missing) = 1\n",
		"b/Known.kt": "package b\n\nclass Known\n",
	}
	ctx := rulestest.Check(t, lkt.New(), Register, catalog.UnresolvedImport, files, nil)
	if got := rulestest.Summary(ctx.Findings()); len(got) != 1 || !strings.Contains(got[0], "declares no Missing") {
		t.Errorf("without the broken file: %v", got)
	}
	unread := unreadPackages(rules.NewContext(rules.Rule{}, Language, nil, []string{"b/Broken.kt", "b/Known.kt"},
		func(string) ([]byte, error) { return []byte("package b\n\nobject O { val x = 1 }\n"), nil }, nil))
	if !unread["b"] {
		t.Errorf("unread packages: %v", unread)
	}
}

// A signed number is a constant: `return -1` from a catch hides the failure
// as much as `return 0`.
func TestErrorToSuccessNegativeConstant(t *testing.T) {
	check(t, catalog.ErrorToSuccess, map[string]string{
		"A.kt": `package a

import java.io.File

fun size(): Int {
    try {
        return File("f").readText().length
    } catch (e: Exception) {
        return -1
    }
}

fun value(): Int = try {
    File("f").readText().length
} catch (e: Exception) {
    -1
}

fun fallback(): Int = runCatching { File("f").readText().length }.getOrElse { -1 }
`,
	},
		"advisory A.kt:8 catch block only does `return -1`: the failure becomes an ordinary value and the exception is not used",
		"advisory A.kt:15 catch block only does `-1`: the failure becomes an ordinary value and the exception is not used",
		"advisory A.kt:19 runCatching { }.getOrElse turns every failure into a fallback value without using the exception",
	)
}

// The grammar reads `@Suppress("X")` before a top-level `fun` without other
// modifiers as an annotated parenthesized expression followed by the
// function; it is still the function's annotation.
func TestSuppressBeforeBareTopLevelFun(t *testing.T) {
	files := map[string]string{
		"B.kt": `package p

@Suppress("MagicNumber")
fun d(): Int {
    try {
        return compute()
    } catch (e: Exception) {
        return 0
    }
}

@Suppress("UNUSED")
private fun e() { TODO() }

@Suppress("unused")
private fun f() = 1

fun compute(): Int = 3
`,
	}
	check(t, catalog.SuppressionDirective, files,
		"advisory B.kt:3 `@Suppress` turns off compiler warnings and inspections MagicNumber for a block, with no reason given",
		"advisory B.kt:12 `@Suppress` turns off compiler warnings and inspections UNUSED for one line, with no reason given",
		"advisory B.kt:15 `@Suppress` turns off compiler warnings and inspections unused for one line, with no reason given",
	)
}

// K6: a type alias may be nullable (typealias Maybe = String?), so a check
// of a name declared with one is not judged.
func TestNeedlessCheckTypeAlias(t *testing.T) {
	check(t, catalog.NeedlessCheck, map[string]string{
		"A.kt": "package a\n\nfun aliasCheck(x: Maybe): Int = if (x == null) 0 else x.length\n\nfun plain(x: String): Int = if (x == null) 0 else x.length\n",
		"B.kt": "package a\n\ntypealias Maybe = String?\n",
	}, "advisory A.kt:5 `x == null` checks parameter x for null, but it is declared `String`, which cannot be null: the check is dead code")
}

// K7: runCatching on a computed receiver dropped as a statement drops its
// failures as much as one on a plain receiver.
func TestDroppedRunCatchingComputedReceiver(t *testing.T) {
	check(t, catalog.EmptyHandler, map[string]string{
		"A.kt": "package a\n\nfun f() {\n    \"abc\".lowercase().runCatching { error(\"failed\") }\n    println(1)\n}\n",
	}, "gate A.kt:4 the result of runCatching { } is dropped: every exception the block throws is discarded")
}

// K9: a failure rethrown (or handled) before the fallback is not turned
// into the fallback value.
func TestRunCatchingHandledBeforeFallback(t *testing.T) {
	check(t, catalog.ErrorToSuccess, map[string]string{
		"A.kt": `package a

fun rethrown(): Int? = runCatching { error("failed") }.onFailure { throw it }.getOrNull()

fun recovered(): Int = runCatching { 1 }.recover { 2 }.getOrDefault(3)

fun mapped(): Int? = runCatching { 1 }.map { it + 1 }.getOrNull()
`,
	}, "advisory A.kt:7 runCatching { }.getOrNull turns every failure into a fallback value without using the exception")
}

// K11: an it inside a nested lambda is that lambda's, not the exception.
func TestGetOrElseNestedIt(t *testing.T) {
	check(t, catalog.ErrorToSuccess, map[string]string{
		"A.kt": `package a

fun nested(): Int = runCatching { error("failed") }.getOrElse { listOf(1).sumOf { it } }

fun reads(): String = runCatching { error("failed") }.getOrElse { it.message ?: "" }

fun named(): String = runCatching { error("failed") }.getOrElse { e -> listOf(e).joinToString { it.toString() } }
`,
	}, "advisory A.kt:3 runCatching { }.getOrElse turns every failure into a fallback value without using the exception")
}

// K12: a try that is a lambda's last expression is its value.
func TestCatchConstantAsLambdaValue(t *testing.T) {
	check(t, catalog.ErrorToSuccess, map[string]string{
		"A.kt": "package a\n\nfun f(): Int? = run {\n    try {\n        1\n    } catch (e: Exception) {\n        null\n    }\n}\n",
	}, "advisory A.kt:6 catch block only does `null`: the failure becomes an ordinary value and the exception is not used")
}

// The unresolved-import rule itself skips a package with a file it could
// not read, not only the helper.
func TestUnresolvedImportRuleSkipsUnreadPackage(t *testing.T) {
	ad := lkt.New()
	parse := func(p, src string) *rules.File {
		pf, err := ad.Parse([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		tree, err := ad.ParseSyntax([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(tree.Close)
		return rules.NewFile(p, model.ClassSource, pf, []byte(src), tree)
	}
	files := map[string]string{
		"a/Use.kt":    "package a\n\nimport b.Missing\nimport c.Gone\n\nfun f(m: Missing, g: Gone) = 1\n",
		"b/Known.kt":  "package b\n\nclass Known\n",
		"b/Broken.kt": "package b\n\nobject O { val x = 1 }\n",
		"c/C.kt":      "package c\n\nclass C\n",
	}
	ctx := rules.NewContext(catalog.Rules[0], Language,
		[]*rules.File{parse("a/Use.kt", files["a/Use.kt"]), parse("b/Known.kt", files["b/Known.kt"]), parse("c/C.kt", files["c/C.kt"])},
		[]string{"a/Use.kt", "b/Broken.kt", "b/Known.kt", "c/C.kt"},
		func(p string) ([]byte, error) { return []byte(files[p]), nil }, nil)
	unresolvedImport(ctx)
	var got []string
	for _, f := range ctx.Findings() {
		got = append(got, f.Key)
	}
	if strings.Join(got, ",") != "import:c.Gone" {
		t.Errorf("findings: %v (b has an unread file; c does not)", got)
	}
}
