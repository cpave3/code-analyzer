package kotlin

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func configWith(t *testing.T, declarations ...string) *config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.ConfigKeys.Declarations = declarations
	return cfg
}

func TestSuppressionDirective(t *testing.T) {
	check(t, catalog.SuppressionDirective, map[string]string{
		"A.kt": `@file:Suppress("UNCHECKED_CAST", "unused")

package a

class A {
    @Suppress("ktlint:standard:max-line-length") // generated table
    val table = listOf(1, 2, 3)

    @Suppress("detekt:LongMethod")
    fun long() {
        println(1)
    }

    @SuppressWarnings("deprecation")
    fun old() = 1

    fun inspected() {
        //noinspection SpellCheckingInspection
        val wrod = 1
        println(wrod)
        val s = "@Suppress in a string"
    }
}
`,
		"B.kt": `/* ktlint-disable */
package b

fun f() = 1 // ktlint-disable max-line-length

// ktlint-disable no-wildcard-imports
fun g() = 2
// ktlint-enable no-wildcard-imports
`,
	},
		"advisory A.kt:1 file-wide suppression: `@file:Suppress` turns off compiler warnings and inspections UNCHECKED_CAST, unused for the whole file, with no reason given",
		"advisory A.kt:6 `@Suppress` turns off ktlint rules ktlint:standard:max-line-length for one line (reason: \"generated table\")",
		"advisory A.kt:9 `@Suppress` turns off detekt rules detekt:LongMethod for a block, with no reason given",
		"advisory A.kt:14 `@SuppressWarnings` turns off compiler warnings and inspections deprecation for one line, with no reason given",
		"advisory A.kt:18 `//noinspection` turns off IntelliJ inspections SpellCheckingInspection for one line, with no reason given",
		"advisory B.kt:1 file-wide blanket suppression: `ktlint-disable` turns off all ktlint rules for the whole file, with no reason given",
		"advisory B.kt:4 `ktlint-disable` turns off ktlint rules max-line-length for one line, with no reason given",
		"advisory B.kt:6 `ktlint-disable` turns off ktlint rules no-wildcard-imports for a block, with no reason given",
	)
}

func TestRelaxedConfig(t *testing.T) {
	check(t, catalog.RelaxedAnalysisConfig, map[string]string{
		"config/detekt/detekt.yml": `build:
  maxIssues: 10 # for now
config:
  validation: true
complexity:
  active: true
  LongMethod:
    active: false
  ComplexCondition:
    active: true
    threshold: 4
naming:
  active: false
style:
  MagicNumber:
    active: 'false'
    ignoreNumbers: ['-1', '0']
`,
		".editorconfig": `root = true

[*.{kt,kts}]
ktlint_code_style = ktlint_official
ktlint_standard_no-wildcard-imports = disabled
ktlint_standard_filename = enabled
# ktlint_standard_max-line-length = disabled
disabled_rules = import-ordering, indent
`,
		"app/lint.xml": `<?xml version="1.0" encoding="UTF-8"?>
<lint>
    <issue id="HardcodedText" severity="ignore" />
    <issue id="UnusedResources" severity="warning" />
</lint>
`,
		"app/build.gradle.kts": `android {
    lint {
        abortOnError = false
        disable += setOf("MissingTranslation", "ObsoleteLintCustomCheck")
    }
}
kotlin {
    compilerOptions {
        allWarningsAsErrors = false
        suppressWarnings.set(true)
    }
}
detekt {
    ignoreFailures = true
}
`,
		"build/generated/detekt.yml": "naming:\n  active: false\n",
	},
		"advisory .editorconfig:5 .editorconfig turns ktlint standard:no-wildcard-imports off (ktlint_standard_no-wildcard-imports = disabled)",
		"advisory .editorconfig:8 .editorconfig turns the ktlint rule import-ordering off (disabled_rules)",
		"advisory .editorconfig:8 .editorconfig turns the ktlint rule indent off (disabled_rules)",
		"advisory app/build.gradle.kts:10 Gradle build turns every Kotlin compiler warning off (suppressWarnings = true)",
		"advisory app/build.gradle.kts:9 Gradle build sets allWarningsAsErrors to false: compiler warnings do not fail the build",
		"advisory app/build.gradle.kts:14 Gradle build sets ignoreFailures = true: the check's failures do not fail the build",
		"advisory app/build.gradle.kts:3 Gradle build sets abortOnError = false: Android lint errors do not fail the build",
		"advisory app/build.gradle.kts:4 Android lint config turns the check MissingTranslation off (disable)",
		"advisory app/build.gradle.kts:4 Android lint config turns the check ObsoleteLintCustomCheck off (disable)",
		"advisory app/lint.xml:3 Android lint config turns the check HardcodedText off (severity ignore)",
		"advisory config/detekt/detekt.yml:2 detekt config lets the build pass with up to 10 issues (build.maxIssues)",
		"advisory config/detekt/detekt.yml:8 detekt config turns the rule complexity.LongMethod off (active: false)",
		"advisory config/detekt/detekt.yml:13 detekt config turns the rule set naming off (active: false)",
		"advisory config/detekt/detekt.yml:16 detekt config turns the rule style.MagicNumber off (active: false)",
	)
}

func TestNeedlessCheck(t *testing.T) {
	check(t, catalog.NeedlessCheck, map[string]string{
		"A.kt": `package a

class A<T>(val t: T) {
    fun declared(name: String, maybe: String?, item: T): Int {
        if (name == null) {
            return 0
        }
        val n = name?.length ?: 0
        if (maybe != null) {
            println(maybe)
        }
        if (item != null) {
            println(item)
        }
        val label: String = "x"
        if (label != null) {
            println(label)
        }
        return n
    }

    fun guarded(maybe: String?, other: String?): Int {
        if (maybe == null) return 0
        val len = maybe!!.length
        requireNotNull(other)
        println(other?.length)
        var v: String? = maybe
        if (v == null) return 1
        return len + v!!.length
    }

    fun shadowed(name: String): Int {
        val f = { name: String? -> name?.length }
        return f(null) ?: 0
    }

    fun <R> generic(r: R): Boolean = r != null

    fun lambdaLater(maybe: String?) {
        if (maybe == null) return
        val f = { maybe!!.length }
        println(f)
    }
}
`,
	},
		"advisory A.kt:5 `name == null` checks parameter name for null, but it is declared `String`, which cannot be null: the check is dead code",
		"advisory A.kt:8 `name?.` checks parameter name for null, but it is declared `String`, which cannot be null: the check is dead code",
		"advisory A.kt:16 `label != null` checks local label for null, but it is declared `String`, which cannot be null: the check is dead code",
		"advisory A.kt:24 `maybe!!` checks maybe for null, but `if (maybe == null) return 0` above already excluded null: the check is dead code",
		"advisory A.kt:26 `other?.` checks other for null, but `requireNotNull(other)` above already excluded null: the check is dead code",
	)
}

// K8: settings in comments and strings are not active.
func TestRelaxedConfigCommentsAndStrings(t *testing.T) {
	check(t, catalog.RelaxedAnalysisConfig, map[string]string{
		"build.gradle.kts": `detekt {
    // ignoreFailures = true
    /* suppressWarnings = true */
}
val example = "allWarningsAsErrors = false"
android {
    lint {
        // disable += "Commented"
        abortOnError = false
    }
}
`,
		"lint.xml": `<lint>
    <!-- <issue id="UnusedResources" severity="ignore" /> -->
    <issue id="HardcodedText" severity="ignore" />
</lint>
`,
	},
		"advisory build.gradle.kts:9 Gradle build sets abortOnError = false: Android lint errors do not fail the build",
		"advisory lint.xml:3 Android lint config turns the check HardcodedText off (severity ignore)",
	)
}
