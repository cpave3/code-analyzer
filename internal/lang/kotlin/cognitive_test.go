package kotlin

import "testing"

// Each value is worked out by hand from the SonarSource definition
// (G. Ann Campbell, "Cognitive Complexity", 2017): +1 for each if, else if,
// else, when, loop, catch, run of like boolean operators, labelled jump and
// recursive call; structures nested in another (or in a lambda or local
// function) add their nesting level as well.
const cognitiveSample = `package p

class C {
    fun when10(x: Int): Int {
        when (x) {
            1 -> return 1
            2 -> return 2
            3 -> return 3
            4 -> return 4
            5 -> return 5
            6 -> return 6
            7 -> return 7
            8 -> return 8
            9 -> return 9
            10 -> return 10
        }
        return 0
    }

    fun sequential(a: Boolean, b: Boolean, c: Boolean): Int {
        if (a) {
            return 1
        }
        if (b) {
            return 2
        }
        if (c) {
            return 3
        }
        return 0
    }

    fun nested(a: Boolean, b: Boolean, c: Boolean): Int {
        if (a) {
            if (b) {
                if (c) {
                    return 1
                }
            }
        }
        return 0
    }

    fun and3(a: Boolean, b: Boolean, c: Boolean) = a && b && c

    fun andOr(a: Boolean, b: Boolean, c: Boolean) = a && b || c

    fun mixed(a: Boolean, b: Boolean, c: Boolean, d: Boolean) = a && (b || c) && d

    fun chain(a: Boolean, b: Boolean): Int {
        if (a) {
            return 1
        } else if (b) {
            return 2
        } else {
            return 3
        }
    }

    fun expression(a: Boolean) = if (a) 1 else 2

    fun lambda(xs: List<Int>): Int {
        return xs.count { x -> if (x > 0) true else false }
    }

    fun caught(f: () -> Unit, log: Boolean) {
        try {
            f()
        } catch (e: Exception) {
            if (log) {
                println(e)
            }
        } finally {
            println("done")
        }
    }

    fun fact(n: Int): Int {
        if (n < 2) {
            return 1
        }
        return n * fact(n - 1)
    }

    fun loops(xs: List<Int>) {
        for (x in xs) {
            while (x > 0) {
                do {
                    println(x)
                } while (x < 0)
            }
        }
    }

    fun labelled(xs: List<List<Int>>) {
        outer@ for (row in xs) {
            for (x in row) {
                if (x < 0) continue@outer
                if (x > 9) break@outer
                if (x == 5) break
            }
        }
        xs.forEach { if (it.isEmpty()) return@forEach }
    }

    fun nullSafe(s: String?): Int {
        val n = s?.length ?: 0
        return s?.trim()?.length ?: n
    }

    fun local(x: Int): Int {
        fun inner(y: Int): Int {
            if (y > 0) {
                return y
            }
            return 0
        }
        return inner(x)
    }

    fun whenNoSubject(x: Int): String {
        return when {
            x < 0 && x > -10 -> "small negative"
            x == 0 -> "zero"
            else -> if (x > 100) "big" else "positive"
        }
    }

    val doubled: Int
        get() {
            if (plain > 0) {
                return plain * 2
            }
            return 0
        }

    val plain = 3
}
`

func TestCognitive(t *testing.T) {
	pf := symbols(t, cognitiveSample)
	want := map[string]int{
		"when10":     1, // when as a whole
		"sequential": 3,
		"nested":     6, // 1 + 2 + 3
		"and3":       1,
		"andOr":      2,
		// a && (b || c) && d: && run, || run, && run again
		"mixed":         3,
		"chain":         3,  // if, else if, else
		"expression":    1,  // if; an expression else is not charged (Sonar Kotlin: else only for a block or an if)
		"lambda":        2,  // if (+1, nesting 1 in the lambda); its expression else is not charged
		"caught":        3,  // catch 1, if inside it 2; finally adds nothing
		"fact":          2,  // if, recursion
		"loops":         6,  // for 1, while 2, do-while 3
		"labelled":      16, // for 1, for 2, three ifs at 3 each, continue@ and break@ 1 each; plain break 0; forEach lambda's if 2; return@ 0
		"nullSafe":      0,
		"local":         2, // the local function's if, nested 1
		"whenNoSubject": 4, // when 1, && 1, if in the else branch 1+1 nesting; its expression else is not charged
		"doubled":       1,
	}
	seen := map[string]bool{}
	for _, s := range pf.Symbols {
		if s.Metrics == nil {
			continue
		}
		seen[s.Name] = true
		if w, ok := want[s.Name]; ok && s.Metrics.Cognitive != w {
			t.Errorf("%s: cognitive %d, want %d", s.Name, s.Metrics.Cognitive, w)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("%s not measured", name)
		}
	}
}

func TestMeasure(t *testing.T) {
	pf := symbols(t, cognitiveSample)
	for _, s := range pf.Symbols {
		switch s.Name {
		case "nested":
			if s.Metrics.MaxNesting != 3 || s.Metrics.Cyclomatic != 4 || s.Metrics.Statements != 5 {
				t.Errorf("nested: %+v", s.Metrics)
			}
		case "chain":
			// the else-if does not nest; the else-if is a decision
			if s.Metrics.MaxNesting != 1 || s.Metrics.Cyclomatic != 3 {
				t.Errorf("chain: %+v", s.Metrics)
			}
		case "when10":
			if s.Metrics.Cyclomatic != 11 {
				t.Errorf("when10: %+v", s.Metrics)
			}
		case "nullSafe":
			// two elvis operators are decisions for cyclomatic complexity
			if s.Metrics.Cyclomatic != 3 {
				t.Errorf("nullSafe: %+v", s.Metrics)
			}
		}
	}
}

func TestParams(t *testing.T) {
	pf := symbols(t, `package p

fun none() = 0

fun String.ext(a: Int, b: Int = 2, vararg rest: String) = 0

class K(val a: Int, val b: Int, val c: Int, val d: Int, val e: Int) {
    constructor(a: Int) : this(a, 0, 0, 0, 0)

    fun five(a: Int, b: String, c: Long, d: Double, e: Boolean = false) = 0
}
`)
	want := map[string]int{"none": 0, "ext": 3, "constructor": 1, "five": 5}
	seen := map[string]bool{}
	for _, s := range pf.Symbols {
		if w, ok := want[s.Name]; ok {
			seen[s.Name] = true
			if s.Metrics.Params != w {
				t.Errorf("%s: params %d, want %d", s.Name, s.Metrics.Params, w)
			}
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("%s not emitted", name)
		}
	}
}

// K3: a secondary constructor without a body is still a callable, with its
// parameters.
func TestBodylessSecondaryConstructor(t *testing.T) {
	pf := symbols(t, "package p\n\nclass K(val a: Int) {\n    constructor(a: Int, b: Int, c: Int, d: Int, e: Int) : this(a + b + c + d + e)\n}\n")
	for _, s := range pf.Symbols {
		if s.Name == "constructor" {
			if s.Metrics == nil || s.Metrics.Params != 5 || s.Container != "K" {
				t.Errorf("constructor: %+v", s)
			}
			return
		}
	}
	t.Error("the bodyless secondary constructor is not a callable")
}

// K4: an if used as a value whose else is an expression is Kotlin's
// ternary: SonarSource's Kotlin implementation charges the else only when it
// is a block or another if.
func TestCognitiveExpressionElse(t *testing.T) {
	pf := symbols(t, `package p

fun ternary(flag: Boolean): Int {
    val a = if (flag) 1 else 0
    val b = if (flag) {
        1
    } else {
        0
    }
    val c = if (flag) 1 else if (a > 0) 2 else 3
    return a + b + c
}
`)
	// a: 1; b: if 1 + block else 1; c: if 1 + else-if 1, its expression else 0
	if got := pf.Symbols[0].Metrics.Cognitive; got != 5 {
		t.Errorf("cognitive %d, want 5", got)
	}
}
