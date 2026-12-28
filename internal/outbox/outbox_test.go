// SPDX-License-Identifier: GPL-3.0-only

package outbox

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"foldkite/internal/phones"
)

const one, two, three = "phone-one", "phone-two", "phone-three"

type fixture struct {
	*Outbox
	t      *testing.T
	phones *phones.Registry
	reopen func() *Outbox
}

// newFixture returns an outbox and three phones that are online.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	registry, err := phones.Open(filepath.Join(dir, "devices.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{one, two, three} {
		if _, err := registry.Pair(id, "iPhone"); err != nil {
			t.Fatal(err)
		}
	}
	reopen := func() *Outbox {
		o, err := Open(filepath.Join(dir, "ToPhone"), dir, registry)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	return &fixture{reopen(), t, registry, reopen}
}

func (f *fixture) add(name, content string, to ...string) {
	f.t.Helper()
	if err := f.Add(name, strings.NewReader(content), to); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) waiting(phone string) []File {
	f.t.Helper()
	list, err := f.Waiting(phone)
	if err != nil {
		f.t.Fatal(err)
	}
	return list
}

func (f *fixture) list() []Sent {
	f.t.Helper()
	list, err := f.List()
	if err != nil {
		f.t.Fatal(err)
	}
	return list
}

func (f *fixture) received(phone, id string) {
	f.t.Helper()
	if err := f.Received(phone, id); err != nil {
		f.t.Fatal(err)
	}
}

func TestOnlyChosenPhonesGetAFile(t *testing.T) {
	f := newFixture(t)
	f.add("猫 1.jpg", "hello", one, two)
	if len(f.waiting(one)) != 1 || len(f.waiting(two)) != 1 || len(f.waiting(three)) != 0 {
		t.Fatal(f.list())
	}
	file, info, err := f.Read(one, "猫 1.jpg")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if b, _ := io.ReadAll(file); string(b) != "hello" || info.Size() != 5 {
		t.Fatalf("%q", b)
	}
	if _, _, err := f.Read(three, "猫 1.jpg"); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	f.Progress(one, "猫 1.jpg", 3)
	if to := f.list()[0].To; len(to) != 2 || to[0].Offset != 3 || to[1].Offset != 0 {
		t.Fatal(to)
	}
}

func TestDeliveredOnceUntilSentAgain(t *testing.T) {
	f := newFixture(t)
	f.add("a.txt", "hello", one, two)
	first := f.waiting(one)[0]
	f.received(one, first.ID)
	f.Outbox = f.reopen() // as after a restart
	if len(f.waiting(one)) != 0 || len(f.waiting(two)) != 1 {
		t.Fatal("one phone's receipt must not count for the other")
	}
	f.received(two, f.waiting(two)[0].ID)

	if err := f.Send("a.txt", []string{one}); err != nil {
		t.Fatal(err)
	}
	again := f.waiting(one)
	if len(again) != 1 || again[0].ID == first.ID || len(f.waiting(two)) != 0 {
		t.Fatal(again)
	}
	f.received(one, first.ID) // a late receipt for the first time
	if len(f.waiting(one)) != 1 {
		t.Fatal("an old receipt must not cancel the new delivery")
	}

	f.add("a.txt", "hello", two) // the same file, dropped on the window again
	if len(f.waiting(two)) != 1 || len(f.list()) != 1 {
		t.Fatal(f.list())
	}
}

// A file waits for the phones it was sent to, and for no other.
func TestPhonesThatAreAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t)
		time.Sleep(phones.OnlineWindow)
		f.phones.Touch(one)
		for _, to := range [][]string{{"phone-nobody"}, {""}, nil} {
			if err := f.Add("a.txt", strings.NewReader("hello"), to); !errors.Is(err, ErrNoTarget) {
				t.Fatal(to, err)
			}
		}
		if list := f.list(); len(list) != 0 {
			t.Fatal(list)
		}
		f.add("z.txt", "first", two)
		time.Sleep(time.Second)
		f.add("a.txt", "second", one, two)
		f.add("a.txt", "second", two) // twice, before it was received
		f.received(one, f.waiting(one)[0].ID)

		time.Sleep(missedAfter - time.Hour)
		f.Outbox = f.reopen() // the PC was restarted in the meantime
		const added = "phone-new"
		if _, err := f.phones.Pair(added, "iPhone"); err != nil {
			t.Fatal(err)
		}
		if len(f.waiting(added)) != 0 || len(f.waiting(three)) != 0 || len(f.waiting(one)) != 0 {
			t.Fatal("a file went to a phone it was not meant for")
		}
		if got := f.waiting(two); len(got) != 2 || got[0].Name != "z.txt" || got[1].Name != "a.txt" {
			t.Fatal("not in the order they were sent:", got)
		}
		f.received(two, f.waiting(two)[0].ID)

		time.Sleep(2 * time.Hour)
		if to := f.list()[0].To; len(to) != 2 || to[0].State != Done || to[1].State != Missed || len(f.waiting(two)) != 0 {
			t.Fatal("an old file must not arrive by surprise", to)
		}
		file, _, err := f.Read(two, "a.txt") // but a download under way may go on
		if err != nil {
			t.Fatal(err)
		}
		file.Close()
		if len(f.waiting(two)) != 1 {
			t.Fatal("the download cannot be finished")
		}
		time.Sleep(missedAfter + time.Hour)
		if len(f.waiting(two)) != 0 {
			t.Fatal("waits forever")
		}
		if err := f.Send("a.txt", []string{two}); err != nil || len(f.waiting(two)) != 1 {
			t.Fatal("cannot be sent again", err)
		}
	})
}

func TestUnpairingCancelsWhatIsWaiting(t *testing.T) {
	f := newFixture(t)
	f.add("a.txt", "hello", one)
	if err := errors.Join(f.phones.Remove(one), f.Forget(one)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.phones.Pair(one, "iPhone"); err != nil {
		t.Fatal(err)
	}
	if len(f.waiting(one)) != 0 {
		t.Fatal("it came back with the phone")
	}
}

func TestHashIsKept(t *testing.T) {
	f := newFixture(t)
	f.add("a.txt", "hello", one)
	f.Outbox = f.reopen()
	list, err := f.WaitingWithHashes(one)
	if err != nil || len(list) != 1 || len(list[0].SHA256) != 64 || f.parcels[f.offered(one)].Sum != list[0].SHA256 {
		t.Fatal(list, err)
	}
	for _, p := range f.parcels { // as written by an earlier version
		p.Sum = ""
	}
	if again, err := f.WaitingWithHashes(one); err != nil || again[0].SHA256 != list[0].SHA256 {
		t.Fatal(again, err)
	}
}

// offered returns the ID of the file that a phone is offered first.
func (f *fixture) offered(phone string) string {
	offers, err := f.offers(phone)
	if err != nil || len(offers) == 0 {
		f.t.Fatal(offers, err)
	}
	return offers[0].id
}

func TestActiveOnlyWhileFetching(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t)
		f.add("a.txt", "hello", one, two)
		if f.Active() {
			t.Fatal("waiting is not a transfer")
		}
		f.Progress(one, "a.txt", 5)
		f.Progress(two, "a.txt", 2)
		f.received(one, f.waiting(one)[0].ID)
		if !f.Active() {
			t.Fatal("the other one is still fetching")
		}
		time.Sleep(progressWindow + time.Second)
		if f.Active() {
			t.Fatal("it has stopped")
		}
	})
}

func TestTakeWaiting(t *testing.T) {
	f := newFixture(t)
	f.add("done.txt", "done", one)
	f.received(one, f.waiting(one)[0].ID)
	f.add("a.txt", "hello", one, two)
	f.received(two, f.waiting(two)[0].ID)
	f.add("b.txt", "mine", one)
	before := f.waiting(one)

	dir := t.TempDir()
	open := func() *Outbox {
		o, err := Open(filepath.Join(dir, "ToPhone"), dir, f.phones)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	next := open()
	if err := next.Add("b.txt", strings.NewReader("another"), []string{three}); err != nil {
		t.Fatal(err)
	}
	m, err := next.TakeWaiting(f.Outbox)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Undo(); err != nil {
		t.Fatal(err)
	}
	if list, _ := open().List(); len(list) != 1 || len(f.waiting(one)) != 2 {
		t.Fatal("undone, but something has changed", list)
	}

	next = open()
	if m, err = next.TakeWaiting(f.Outbox); err != nil {
		t.Fatal(err)
	}
	if err := m.Finish(); err != nil {
		t.Fatal(err)
	}
	next = open()
	after, err := next.WaitingWithHashes(one)
	if err != nil || len(after) != 2 || after[0].ID != before[0].ID || after[1].Name != "b (2).txt" {
		t.Fatal(before, after, err)
	}
	if list, _ := next.Waiting(two); len(list) != 0 {
		t.Fatal("sent twice", list)
	}
	file, _, err := next.Read(one, "b (2).txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if b, _ := io.ReadAll(file); string(b) != "mine" {
		t.Fatalf("%q", b)
	}
	if list := f.list(); len(list) != 1 || list[0].Name != "done.txt" {
		t.Fatal("left behind:", list)
	}
}

func TestInvalidNames(t *testing.T) {
	f := newFixture(t)
	for _, name := range []string{"", "../x", `..\x`, "a/b", "a. "} {
		if _, err := f.Path(name); !errors.Is(err, ErrInvalid) {
			t.Errorf("Path(%q): %v", name, err)
		}
		if _, _, err := f.Read(one, name); !errors.Is(err, ErrInvalid) {
			t.Errorf("Read(%q): %v", name, err)
		}
	}
}

func TestForget(t *testing.T) {
	f := newFixture(t)
	f.add("a.txt", "hello", one, two)
	if err := f.Forget(one); err != nil {
		t.Fatal(err)
	}
	if to := f.list()[0].To; len(to) != 1 || to[0].ID != two {
		t.Fatal(to)
	}
}

// A phone may confirm a file at the moment the user sends another one.
func TestSendingWhileAnotherFileIsConfirmed(t *testing.T) {
	f := newFixture(t)
	const n = 200
	var all sync.WaitGroup
	all.Go(func() {
		for i := range n {
			f.add(fmt.Sprintf("%d.txt", i), fmt.Sprint(i), one)
		}
	})
	all.Go(func() {
		for range n {
			if err := f.Received(two, "nothing"); err != nil {
				t.Error(err)
			}
		}
	})
	all.Wait()
	if got := len(f.waiting(one)); got != n {
		t.Fatalf("%d of %d files are waiting", got, n)
	}
}

func TestTooLargeForTheDisk(t *testing.T) {
	o, err := Open(t.TempDir(), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.CheckSpace(1 << 60); !errors.Is(err, ErrSpace) {
		t.Fatal(err)
	}
	if err := o.CheckSpace(1); err != nil {
		t.Fatal(err)
	}
}

// A phone can only ask for names that SafeName would not change.
func TestEveryFileThatIsSentIsOffered(t *testing.T) {
	long := strings.Repeat("a", 200) + ".txt"
	for _, names := range [][]string{{long, long}, {"a." + long, "a." + long}, {"b." + long[:150], "b." + long[:150]}, {". report.txt"}, {".CON.txt"}, {"\u202e.hidden"}, {"...", ".."}} {
		f := newFixture(t)
		for i, name := range names {
			f.add(name, fmt.Sprint(i), one)
		}
		if n := len(f.waiting(one)); n != len(names) {
			t.Errorf("%.20q: %d of %d files are offered", names, n, len(names))
		}
	}
}
