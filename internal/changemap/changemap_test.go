package changemap_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/changemap"
	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/engine"
	"github.com/cameron/code-evaluator/internal/languages"
)

const relabel = `namespace Orders.Domain;

public static class %s
{
    public static string Who() => "Admin Manager";
}
`

var base = map[string]string{
	"packages/core/Core/Core.csproj": "<Project/>",
	"packages/core/Core/EventContracts/ThingCreatedEvent.cs": `namespace Core.EventContracts;

public sealed record ThingCreatedEvent
{
    public string Id { get; set; } = "";
}
`,
	"packages/core/Core/Labeler.cs": `namespace Core;

public class Labeler
{
    public string Label(string id) => id;
}
`,
	"packages/core/Core/Caller.cs": `namespace Core;

public class Caller
{
    public string Run(Labeler l) => l.Label("x");
}
`,
	"services/things/Things.Service/Things.Service.csproj": "<Project/>",
	"services/things/Things.Service/Functions/GetThingFunction.cs": `namespace Things.Service.Functions;

public class GetThingFunction
{
    [Function(nameof(GetThing))]
    public string GetThing([HttpTrigger(AuthorizationLevel.Anonymous, "get")] HttpRequest req) => "thing";
}
`,
	"services/orders/Orders.Domain/Orders.Domain.csproj": "<Project/>",
	"services/orders/Orders.Domain/OrderService.cs": `using Core;

namespace Orders.Domain;

public class OrderService
{
    public string Place(string id) => id;
}
`,
	"services/orders/Orders.Domain/A.cs": strings.Replace(relabel, "%s", "A", 1),
	"services/orders/Orders.Domain/B.cs": strings.Replace(relabel, "%s", "B", 1),
	"services/orders/Orders.Domain/C.cs": strings.Replace(relabel, "%s", "C", 1),
	"services/orders/Orders.Domain/D.cs": strings.Replace(relabel, "%s", "D", 1),
	"packages/core/Core/Legacy.cs": `namespace Core;

public class Legacy
{
}
`,
	"packages/core/Core/Uses.cs": `namespace Core;

public class Uses
{
    public Legacy Old { get; set; }
}
`,
	"services/orders/Orders.Domain/IDb.cs": `namespace Orders.Domain;

public interface IDb
{
    void Save(string what);
}
`,
	"services/orders/Orders.Domain/PlaceOrderFunction.cs": `namespace Orders.Domain;

public class PlaceOrderFunction(OrderService service, IDb db)
{
    [Function(nameof(PlaceOrder))]
    public string PlaceOrder([HttpTrigger(AuthorizationLevel.Anonymous, "post")] HttpRequest req)
    {
        db.Save("order");
        return service.Place("x").ToString();
    }
}
`,
	"services/orders/Orders.Domain/Models/Order.cs": `namespace Orders.Domain.Models;

public record Order
{
    public string Id { get; set; } = "";
    public string? Old { get; set; }
}
`,
	"apps/package.json":        "{}",
	"apps/portal/package.json": `{"name":"portal"}`,
	"apps/portal/src/page.ts": `export function page(): string {
  return "page";
}
`,
}

// target changes base: a relabel in A, B and C; the same relabel plus a
// real edit in D's hunk; a publisher, a subscriber and a client call that
// did not exist; a signature change with an unchanged caller; and it
// deletes Legacy.cs, which unchanged Uses.cs still names.
var target = map[string]string{
	"services/orders/Orders.Domain/A.cs": strings.Replace(strings.Replace(relabel, "%s", "A", 1), "Admin Manager", "Listings Admin", 1),
	"services/orders/Orders.Domain/B.cs": strings.Replace(strings.Replace(relabel, "%s", "B", 1), "Admin Manager", "Listings Admin", 1),
	"services/orders/Orders.Domain/C.cs": strings.Replace(strings.Replace(relabel, "%s", "C", 1), "Admin Manager", "Listings Admin", 1),
	"services/orders/Orders.Domain/D.cs": strings.Replace(strings.Replace(relabel, "%s", "D", 1), `Who() => "Admin Manager";`, `Who() => "Listings Admin" + Suffix();
    public static string Suffix() => "!";`, 1),
	"services/orders/Orders.Domain/OrderService.cs": `using Core;
using Core.EventContracts;

namespace Orders.Domain;

public class OrderService(IDb db)
{
    public object Place(string id)
    {
        db.Save(id);
        return new ThingCreatedEvent { Id = new Labeler().Label(id, true) };
    }
}
`,
	"services/things/Things.Service/Functions/ThingCreatedFunction.cs": `namespace Things.Service.Functions;

public class ThingCreatedFunction
{
    [EventSubscription(typeof(ThingCreatedEvent))]
    [Function(nameof(ThingCreated))]
    public void ThingCreated([QueueTrigger("thingcreatedevent")] ThingCreatedEvent message) { }
}
`,
	"packages/core/Core/Labeler.cs": `namespace Core;

public class Labeler
{
    public string Label(string id, bool upper) => upper ? id.ToUpper() : id;
}
`,
	"services/orders/Orders.Domain/Models/Order.cs": `namespace Orders.Domain.Models;

public record Order
{
    public string Id { get; set; } = "";
    public string? ThingId { get; set; }

    [Obsolete("gone")]
    public string? Old { get; set; }
}
`,
	"apps/portal/src/page.ts": `import { useGetThing } from '@x/agx.things.client';

export function page(): string {
  return useGetThing();
}
`,
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, c := range files {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func build(t *testing.T) *changemap.Map { return buildRange(t, "HEAD", mapConfig(t)) }

// mapConfig is the README's wiring example and one store, IDb.
func mapConfig(t *testing.T) config.ChangeMap {
	return config.ChangeMap{Wiring: wiring(t), Stores: []config.Store{{Name: "Db", Kind: "database", Types: []string{"IDb"}}}}
}

// wiring is the example map.wiring configuration the README documents.
func wiring(t *testing.T) config.Wiring {
	t.Helper()
	c, err := config.Load("testdata/wiring.codeeval.json")
	if err != nil {
		t.Fatal(err)
	}
	return c.Map.Wiring
}

func buildRange(t *testing.T, targetRef string, cm config.ChangeMap) *changemap.Map {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	write(t, dir, base)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	git(t, dir, "tag", "base")
	write(t, dir, target)
	git(t, dir, "rm", "-q", "packages/core/Core/Legacy.cs")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "target")
	ev, err := engine.New(engine.Options{RepoPath: dir, Config: config.Default(), Langs: languages.Default()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ev.Close)
	bsha, bs, err := ev.ResolveSnapshot("base")
	if err != nil {
		t.Fatal(err)
	}
	tsha, ts, err := ev.ResolveSnapshot(targetRef)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := ev.ChangeSet(bs, ts)
	if err != nil {
		t.Fatal(err)
	}
	m, err := changemap.BuildChange(changemap.Input{Repository: "fixture", Base: changemap.Rev{Ref: "base", Commit: bsha},
		Target: changemap.Rev{Ref: targetRef, Commit: tsha}, BaseSnap: bs, TargetSnap: ts, Change: cs, Map: cm})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func hunksOf(m *changemap.Map, file string) []*changemap.Hunk {
	var out []*changemap.Hunk
	for _, h := range m.Hunks {
		if strings.HasSuffix(h.File, file) {
			out = append(out, h)
		}
	}
	return out
}

// Every hunk sits in exactly one cluster or fold, and the relabel fold
// holds only the pure hunks: D's hunk, which also adds a call, is ejected.
func TestEveryHunkClaimedOnceAndFoldsArePure(t *testing.T) {
	m := build(t)
	if len(m.Uncharted) != 0 || m.Stats.ImpureFoldHunks != 0 {
		t.Fatalf("uncharted %v, impure %d", m.Uncharted, m.Stats.ImpureFoldHunks)
	}
	owners := map[string]int{}
	for _, g := range append(append([]*changemap.Group{}, m.Clusters...), m.Folds...) {
		for _, id := range append(append([]string{}, g.Hunks...), g.Tests...) {
			owners[id]++
		}
	}
	for _, h := range m.Hunks {
		if owners[h.ID] != 1 || h.Owner == "" {
			t.Errorf("hunk %s in %s claimed %d times (owner %q)", h.ID, h.File, owners[h.ID], h.Owner)
		}
	}
	kind := map[string]string{}
	for _, g := range append(append([]*changemap.Group{}, m.Clusters...), m.Folds...) {
		kind[g.ID] = g.Kind
	}
	for _, f := range []string{"A.cs", "B.cs", "C.cs"} {
		if hs := hunksOf(m, f); len(hs) != 1 || kind[hs[0].Owner] != "relabel" {
			t.Errorf("%s: want its one hunk in the relabel fold, got %+v", f, hs)
		}
	}
	if len(hunksOf(m, "D.cs")) == 0 {
		t.Fatal("D.cs has no hunks")
	}
	for _, h := range hunksOf(m, "D.cs") {
		if kind[h.Owner] != "cluster" {
			t.Errorf("D.cs hunk %v has an edit besides the relabel and must not be folded (owner %s)", h.New, h.Owner)
		}
	}
}

// The wiring pass finds the new publisher → subscriber link through the
// event and the new client → HTTP function link, and nothing else.
func TestWiringDelta(t *testing.T) {
	m := build(t)
	got := map[string]string{}
	for _, w := range m.Wiring {
		for _, l := range w.Links {
			got[w.Kind+" "+w.Name+" "+filepath.Base(l.From)+" → "+filepath.Base(l.To)] = l.Status
		}
	}
	want := map[string]string{
		"event ThingCreatedEvent OrderService.cs → ThingCreatedFunction.cs": "added",
		"http GetThing page.ts → GetThingFunction.cs":                       "added",
	}
	if len(got) != len(want) {
		t.Fatalf("wiring %v, want %v", got, want)
	}
	for k, st := range want {
		if got[k] != st {
			t.Errorf("%s: got %q, want %q (all: %v)", k, got[k], st, got)
		}
	}
}

// Without a map.wiring configuration CodeEval knows no project's
// conventions and draws no wiring.
func TestNoWiringWithoutConfig(t *testing.T) {
	if m := buildRange(t, "HEAD", config.ChangeMap{}); len(m.Wiring) != 0 {
		t.Fatalf("wiring without config: %+v", m.Wiring)
	}
}

// The hierarchy opens at areas named from the manifests, and a changed
// symbol is at most four expansions away.
func TestHierarchy(t *testing.T) {
	m := build(t)
	var top []string
	for _, n := range m.Nodes {
		if n.Parent == "" && !n.Context {
			top = append(top, n.Label)
		}
	}
	want := "apps/portal packages/core services/orders services/things"
	if strings.Join(sorted(top), " ") != want {
		t.Errorf("top level %v, want %s", top, want)
	}
	if m.Stats.FirstScreen > changemap.MaxTop || m.Stats.MaxDepth > 4 {
		t.Errorf("first screen %d, depth %d", m.Stats.FirstScreen, m.Stats.MaxDepth)
	}
}

// Caller.cs is unchanged and uses Label, whose signature changed: it is an
// ≈ caller, qualified by its type's name.
func TestUnchangedCallers(t *testing.T) {
	m := build(t)
	for _, c := range m.Callers {
		if c.Name == "Label" {
			if c.Count != 1 || c.Qualified == nil || *c.Qualified != 1 || len(c.Sample) != 1 || !strings.HasSuffix(c.Sample[0].File, "Caller.cs") {
				t.Fatalf("Label callers %+v", c)
			}
			return
		}
	}
	t.Fatalf("no ≈ callers for Label: %+v", m.Callers)
}

// A deleted type's callers are searched by its base declaration: Uses.cs
// still names Legacy, which no longer exists at the target.
func TestCallersOfDeletedType(t *testing.T) {
	m := build(t)
	for _, c := range m.Callers {
		if c.Name == "Legacy" {
			if c.Count != 1 || len(c.Sample) != 1 || !strings.HasSuffix(c.Sample[0].File, "Uses.cs") {
				t.Fatalf("Legacy callers %+v", c)
			}
			return
		}
	}
	t.Fatalf("no ≈ callers for Legacy: %+v", m.Callers)
}

// An empty change writes empty arrays, not null: the page reads them
// without guards.
func TestEmptyChangeHasArrays(t *testing.T) {
	b, err := json.Marshal(buildRange(t, "base", config.ChangeMap{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"nodes":[]`, `"edges":[]`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("want %s in %s", k, b)
		}
	}
}

func sorted(s []string) []string {
	out := append([]string{}, s...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// The HTTP function PlaceOrder reaches the changed OrderService.Place
// through its typed constructor parameter, and Place publishes an event
// the new ThingCreatedFunction handles: one sequence shows both, with the
// store call the function makes.
func TestSequenceFromEntrypoint(t *testing.T) {
	v := build(t).Views
	var entry *changemap.Entrypoint
	for _, e := range v.Entrypoints {
		if e.Kind == "http" && e.Name == "PlaceOrder" {
			entry = e
		}
	}
	if entry == nil || entry.Reaches < 2 {
		t.Fatalf("no PlaceOrder entrypoint reaching the change: %+v", v.Entrypoints)
	}
	s := v.Sequences[entry.ID]
	labels := map[string]*changemap.Message{}
	for _, m := range s.Messages {
		labels[m.Label] = m
	}
	place, event, store := labels["Place"], labels["event ThingCreatedEvent"], labels["Save"]
	if place == nil || place.Approx || !place.Changed || !strings.HasSuffix(place.Site.File, "PlaceOrderFunction.cs") || place.Site.Line != 9 {
		t.Errorf("Place: want an exact call to changed code from PlaceOrderFunction.cs:9, got %+v", place)
	}
	if event == nil || event.Kind != "event" || !event.Changed {
		t.Errorf("event: %+v", event)
	}
	if store == nil || store.Kind != "store" || store.Returns != "" {
		t.Errorf("store: want a write with no return, got %+v (all %v)", store, labels)
	}
	if place != nil && place.Returns != "Place" { // its result is used, so data comes back
		t.Errorf("Place returns %q", place.Returns)
	}
	if len(s.Participants) > changemap.MaxParticipants || len(s.Messages) > changemap.MaxMessages {
		t.Errorf("sequence too big: %d participants, %d messages", len(s.Participants), len(s.Messages))
	}
}

// The architecture draws the changed components, the store and the event
// between orders and things.
func TestArchitecture(t *testing.T) {
	a := build(t).Views.Architecture
	nodes := map[string]*changemap.DNode{}
	for _, n := range a.Nodes {
		nodes[n.ID] = n
	}
	if n := nodes["c:services/orders"]; n == nil || n.Status != "changed" || n.Kind != "service" {
		t.Errorf("orders: %+v", n)
	}
	if n := nodes["s:Db"]; n == nil || n.Kind != "database" {
		t.Errorf("store: %+v", n)
	}
	found := false
	for _, e := range a.Edges {
		if e.From == "c:services/orders" && e.To == "c:services/things" && e.Kind == "event" {
			found = len(e.Sites) > 0
		}
	}
	if !found || len(a.Nodes) > changemap.MaxArchNodes {
		t.Errorf("want an event orders → things with sources, at most %d nodes: %+v", changemap.MaxArchNodes, a.Edges)
	}
}

// The ERD shows Order's added and newly obsolete columns.
func TestERD(t *testing.T) {
	for _, e := range build(t).Views.ERD.Entities {
		if e.ID != "Order" {
			continue
		}
		cols := map[string]string{}
		for _, c := range e.Columns {
			cols[c.Name] = c.Status
		}
		if e.Status != "changed" || cols["ThingId"] != "added" || cols["Old"] != "obsolete" || cols["Id"] != "same" {
			t.Fatalf("Order: %s %v", e.Status, cols)
		}
		return
	}
	t.Fatal("no Order entity")
}
