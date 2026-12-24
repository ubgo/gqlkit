package commandspec

import (
	"strings"
	"testing"
)

// TestFirstSentence (class guard, blind test 8, J38): a summary stopped at
// the first ". ", so it was cut inside "e.g.", "No." or "vs.", and a text
// without one (Japanese, a question) was not cut at all. "|" is where each
// text's first sentence ends; none: it is all one.
func TestFirstSentence(t *testing.T) {
	t.Parallel()
	for _, marked := range []string{
		// The report's: a full stop inside a sentence.
		"Lists items, e.g. todos and notes.", "Lists items, e.g. Todo and Note.| Newest first.", "Lists items (e.g. todos) by age.", "Lists items (e.g. Todos) by age.",
		"No. of open todos per user.", "Finds order No. 5.| Fails for none.", "Compare a vs. b.", "Compare A vs. B. Slow.", "Sends the invoice, i.e. the PDF, to the client.",
		"Sends the invoice, i.e. PDF.", "Reads Acme Inc. orders.", "Reads Acme Inc. Orders.", "Lists todos, notes, etc. by age.", "Lists todos, notes, etc.| Newest first.",
		"Approx. count of rows.", "Approx. 20 rows.", "Greets Dr. Smith.", "Lists U.S. orders.", "Lists U.S. Orders.", "Opens at 9 a.m. daily.",
		"See Fig. 3 for it.| Then go.", "Takes max. 20 items.", "Reads Sec. 4 only.", "By J. Smith.| Later.", "1. Create it.| 2. Go.", "Wait... then go.", "Wait...| Then go.",
		// Where one does end.
		"Lists todos.| Newest first.", "Lists todos.", "Lists todos", "Lists todos.| 20 per page.", "Lists todos.| `sort` orders them.", "Lists todos.| createdAt orders them.", "Lists todos.| (Slow.)",
		"Returns true or no.| Then goes.", "Runs v1.2.| Then stops.", "Uses config.json.| Then stops.", "Uses 1.5 of it.| Then stops.", "Is it on?| Says so.", "Runs it now!| Beware.",
		`Says "done."| Then goes.`, "Reads it (all.)| Then goes.", "Reads **it.**| Then goes.", "Lists todos.\nNewest first.", "Lists\ntodos.| Newest first.",
		// Other languages.
		"一覧を返します。|新しい順です。", "项目列表。|按时间排序。", "削除しますか？|はい。", "本当！？|はい。", "「完了。」|次へ。", "Listet Einträge, z. B. Aufgaben.| Neueste zuerst.", "Zeigt Nr. 5 bzw. Seite 2.| Danach nichts.",
		"Список задач.| Новые первыми.", "Список задач по дате", "Liste les tâches.| Écrit tout.", "Lista las tareas.| ¿Cuáles?", "Λίστα εργασιών.| Νέες πρώτα.",
		"सभी कार्य दिखाता है।| नए पहले।", "قائمة المهام.| الأحدث أولا.", "هل هو نشط؟| نعم.", "تمام کام۔| نئے پہلے۔", "רשימת משימות.| חדשות קודם.",
		// Only the first paragraph.
		"Lists todos|\n\nNewest first.", "Lists todos|\r\n \r\nNewest first.",
		"", ".", "...", "?",
	} {
		text := strings.Replace(marked, "|", "", 1)
		want := strings.Join(strings.Fields(marked), " ")
		if i := strings.Index(marked, "|"); i >= 0 {
			want = strings.Join(strings.Fields(marked[:i]), " ")
		} else if marked == "Lists todos.\nNewest first." {
			want = "Lists todos."
		}
		got := FirstSentence(text)
		if got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
		if got != "" && len(got) < len(text) && EndsSentence(got) && !StartsWithSentence(text, got) {
			t.Errorf("%q: the agent page says %q twice", text, got)
		}
	}
}
