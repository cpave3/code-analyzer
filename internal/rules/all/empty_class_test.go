package all

import (
	"testing"

	lcs "github.com/cameron/code-evaluator/internal/lang/csharp"
	lkt "github.com/cameron/code-evaluator/internal/lang/kotlin"
	lts "github.com/cameron/code-evaluator/internal/lang/typescript"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/csharp"
	"github.com/cameron/code-evaluator/internal/rules/kotlin"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
	"github.com/cameron/code-evaluator/internal/rules/typescript"
)

func TestEmptyClass(t *testing.T) {
	wantFindings(t, rulestest.Run(t, lts.New(), typescript.Register, catalog.EmptyClass, map[string]string{"src/a.ts": `export class Placeholder {}
export class NotFound extends Error {}
@Injectable() export class Service {}
export abstract class Shape {}
declare class Ambient {}
export class Token<T> {}
export class Documented {
  // members arrive with the importer
}
`, "src/a.test.ts": "class Fake {}\n"}), "class `Placeholder` is empty: give it its members, use an interface or a type alias if it only names a type, or remove it")

	fs := rulestest.Run(t, lcs.New(), csharp.Register, catalog.EmptyClass, map[string]string{"P.cs": `class Placeholder { }
class Bare;
public partial class Generated { }
[Serializable] class Marked { }
class Derived : Base { }
abstract class Shape { }
class Token<T> { }
class Primary(int x) { }
static class Helpers { }
`})
	wantFindings(t, fs, "class `Placeholder` is empty", "class `Bare` is empty", "class `Helpers` is empty")

	wantFindings(t, rulestest.Run(t, lkt.New(), kotlin.Register, catalog.EmptyClass, map[string]string{"src/main/kotlin/p/P.kt": `package p

class Placeholder
class Unit()
class Point(val x: Int)
open class Derived : Base()
@Serializable class Marked
sealed class Event
data class Row(val a: Int)
interface Port
class Token<T>
enum class Kind { A }
abstract class Shape
class Braced { }
object Singleton
`}), "class `Placeholder` is empty", "class `Unit` is empty", "class `Braced` is empty")
}
