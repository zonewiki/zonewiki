package access

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/said"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// nobodyNotAsked: the methods of Access that take an asker and are no
// question put here, each with why.
var nobodyNotAsked = map[string]string{
	"UnderBoth":         "runs what it is given",
	"UnderOneSet":       "runs what it is given",
	"SettingsUnder":     "gives the settings, whoever asks",
	"Clone":             "takes streams; what judges it, clonesStore, is asked below",
	"ListedStatsAround": "takes a function; ListedAround's pages",
	"PastSeer":          "gives a question to ask on, put below",
	"IgnoredSaid":       "words an error it is given",
}

// nobodyHears: the methods whose answer to nobody is something, each with
// why that lets no one in. The last ones don't judge their asker: what a
// share's route shows asks none of them (OpenShare, in pages).
var nobodyHears = map[string]string{
	"ChangesNothing": "yes: changes nothing",
	"GuideRefused":   "yes: refused",
	"ReadOnly":       "yes: no writing",
	"LacksPrivate":   "yes: no private place is there",
	"ReachesLess":    "yes: fewer places than its name's",
	"SpacesUntold":   "whether a space is left out of what is told, none named",
	"PlacesTold":     "nil: no place of theirs is unread",
	"TaskFileTold":   "nil: no record of theirs is unread",
	"GroupKept":      "nil: no group includes it; who may remove one is ManagesGroup's",
	"SpaceTop":       "by the folder's name alone",
	"NameFor":        "NameUnseen (asked below)",
	"FolderNameFor":  "NameUnseen (asked below)",
	"PagesAround":    "ListedAround's",
	"ListedAround":   "every page, whoever asks: for judging links; the caller asks who sees each",
	"MarkLabel":      "a space's title: the caller has asked who sees it (MarkLabelTo asks)",
	"OfferedTitle":   "a space's title in a move's question: the caller has asked",
}

// nobodyArgs: what a question is put with for each parameter's type, every
// place and name of the wiki it is asked in.
func nobodyArgs(ac *Access) map[reflect.Type][]any {
	args := map[reflect.Type][]any{}
	add := func(vs ...any) {
		for _, v := range vs {
			args[reflect.TypeOf(v)] = append(args[reflect.TypeOf(v)], v)
		}
	}
	add(Nobody(), ac.Settings(), 7, true, Less{}, []string{"main/zebra.md", "dev/zebra.md"}, []history.FileChange{{Path: "dev/zebra.md", Kind: 'M'}})
	add("", "main", "main/zebra", "main/zebra.md", "main/plans", "main/wiki-guide", "main/agents", "dev", "dev/zebra", "dev/agents", "~/alice/home", "~/alice/home/zebra",
		"~/"+store.Visitor+"/home/x", "main/_assets/zebra.png", "alice", "ab12cd34")
	add(place.Everyone(), SpacePlace("dev"), place.Place{Kind: place.OfUser, Name: "alice"}, place.Place{Kind: place.OfUser, Name: store.Visitor},
		place.Place{Kind: place.OfNoOne}, place.Place{Kind: place.OfGuide})
	for _, o := range []Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("alice")} {
		add(o, tasksyntax.ListInfo{Ref: "zebra", Name: "zebra", Owner: o}, &Task{Owner: o})
	}
	args[reflect.TypeOf([]Owner{})] = []any{[]Owner{taskmodel.SharedOwner()}}
	return args
}

// nobodyCalls: m called with every choice of args for its parameters; nil
// where a type has none.
func nobodyCalls(m reflect.Value, args map[reflect.Type][]any, each func(in []reflect.Value, out []reflect.Value)) bool {
	in := make([]reflect.Value, m.Type().NumIn())
	var put func(i int) bool
	put = func(i int) bool {
		if i == len(in) {
			call := m.Call
			if m.Type().IsVariadic() {
				call = m.CallSlice
			}
			each(slices.Clone(in), call(in))
			return true
		}
		given := args[m.Type().In(i)]
		for _, v := range given {
			in[i] = reflect.ValueOf(v)
			if !put(i + 1) {
				return false
			}
		}
		return len(given) > 0
	}
	return put(0)
}

// nobodyGiven: why out, a question's answer to nobody, gives something: a
// yes, a list with something in it, a name of what is kept that wasn't in
// the question. "": nothing. A lone nil error is a yes; Said, words that
// refuse, is one where it is empty.
func nobodyGiven(asked string, out []reflect.Value) string {
	for _, v := range out {
		switch x := v.Interface().(type) {
		case nil: // an error's nil
			if len(out) == 1 {
				return "no refusal"
			}
		case error:
			return "" // it answered nothing else
		case bool:
			if x {
				return "yes"
			}
		case said.Said:
			if v.IsZero() {
				return "no refusal"
			}
		case string:
			for _, word := range []string{"zebra", "Zebra", "alice", "bob", "dev"} {
				if strings.Contains(x, word) && !strings.Contains(asked, word) {
					return fmt.Sprintf("%q", x)
				}
			}
		default:
			if k := v.Kind(); k == reflect.Slice || k == reflect.Map {
				if v.Len() > 0 {
					return fmt.Sprintf("%+v", x)
				}
			} else if !v.IsZero() {
				return fmt.Sprintf("%+v", x)
			}
		}
	}
	return ""
}

// Nobody, who a share link's request is asked as, is let in nowhere and told
// nothing by any question of the access layer that takes an asker, a new one
// too, on a wiki whose main space takes in everyone, visitors with them.
func TestNobodyIsAnsweredNothing(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/zebra": "# Zebra\n", "main/agents": "# Zebra\n", "dev/zebra": "# Zebra\n", "~/alice/home/zebra": "# Zebra\n"})
	withUsers(t, ac, "alice", "bob")
	writeSpaceFile(t, ac, "main", "title = Zebra all\nmembers = everyone:writes\n")
	writeSpaceFile(t, ac, "dev", "title = Zebra dev\nmembers = alice:owns, bob:writes\n")
	ac.Cfg.Public = store.PublicEdit // a visitor writes there too
	visitor := AsUser(store.Visitor)
	if !ac.CanWrite(visitor, "main/zebra") || !ac.CanWrite(AsUser("alice"), "dev/zebra") {
		t.Fatal("the wiki takes in no visitor, or not alice: the test asks nothing")
	}
	if n := Nobody(); n.Name != store.Visitor || n.Under != nil || n.Since != nil || !ac.ChangesNothing(n) {
		t.Errorf("nobody is %#v", n)
	}
	args, asked := nobodyArgs(ac), 0
	acv := reflect.ValueOf(ac)
	for i := range acv.NumMethod() {
		name, m := acv.Type().Method(i).Name, acv.Method(i)
		takes := false
		for j := range m.Type().NumIn() {
			takes = takes || m.Type().In(j) == reflect.TypeFor[Asker]()
		}
		if !takes || nobodyNotAsked[name] != "" {
			continue
		}
		asked++
		if _, ok := nobodyHears[name]; ok {
			continue
		}
		told := map[string]bool{}
		if !nobodyCalls(m, args, func(in, out []reflect.Value) {
			q := []string{}
			for _, v := range in {
				if _, who := v.Interface().(Asker); !who && v.Type() != reflect.TypeFor[*people.Settings]() {
					q = append(q, fmt.Sprintf("%+v", v.Interface()))
				}
			}
			if gives := nobodyGiven(strings.Join(q, " "), out); gives != "" && len(told) < 3 {
				told[fmt.Sprintf("%s(%s): %s", name, strings.Join(q, ", "), gives)] = true
			}
		}) {
			t.Errorf("%s takes a type nobodyArgs has nothing of: add it, or say in nobodyNotAsked why not", name)
		}
		for said := range told {
			t.Error("nobody is given something: " + said)
		}
	}
	if asked < 80 {
		t.Errorf("%d questions found that take an asker: the test asks too little", asked)
	}
	for _, slug := range []string{"main/zebra", "main/new", "main/agents", "dev/zebra", "~/alice/home/zebra", "main/wiki-guide"} {
		if n, f := ac.NameFor(Nobody(), slug), ac.FolderNameFor(Nobody(), slug); n != NameUnseen || f != NameUnseen {
			t.Errorf("%s: judged %v, as a folder %v", slug, n, f)
		}
		if ac.PastSeer(Nobody()).At(slug + ".md") {
			t.Errorf("%s: its past is seen", slug)
		}
	}
	if UploadedBy(Nobody(), store.Visitor) || UploadedBy(Nobody(), "alice") {
		t.Error("an upload is nobody's")
	}
	if key, _, ok := place.StoreOf("main/zebra"); !ok || ac.PastSeer(Nobody()).ReadsStore(storage.StoreKey(key)) || ac.clonesStore(Nobody(), storage.StoreKey(key)).Verdict == Clones {
		t.Error("the main space's history is read, or cloned")
	}
	if scope, err := ac.SeenScope(Nobody()); err != nil || !reflect.DeepEqual(scope, storage.Scope{}) {
		t.Errorf("a list reads %+v, %v", scope, err)
	}
}
