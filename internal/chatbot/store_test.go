package chatbot

import "testing"

func TestOnlyAMembersEqualsActLikeTheOwner(t *testing.T) {
	o := Owner{Member: Member{User: "U0OWNER", Team: "T0TEAM"}, Invited: []Member{{User: "U0ANNA", Team: "T0TEAM"}, {User: "U0OLD", Team: "T0ELSE"}}}
	for _, c := range []struct {
		user, team string
		want       bool
	}{
		{"U0OWNER", "T0TEAM", true}, {"U0ANNA", "T0TEAM", true}, {"U0ANNA", "", true}, {"U0CLARA", "T0TEAM", false},
		{"U0ANNA", "T0ELSE", false}, {"U0OLD", "T0ELSE", false}, {"U0OLD", "T0TEAM", false}, {"", "T0TEAM", false},
	} {
		if _, got := o.May(c.user, c.team); got != c.want {
			t.Errorf("%s in %q may act: %t", c.user, c.team, got)
		}
	}
	if got := o.Members("T0TEAM"); len(got) != 2 || got[1].User != "U0ANNA" {
		t.Fatalf("members %+v", got)
	}
	if (Owner{}).Members("T0TEAM") != nil || o.Members("T0ELSE") != nil {
		t.Fatal("a bot without an owner there has members")
	}
}

func TestAfterOrdersRefsAsNumbers(t *testing.T) {
	if !After("1700000000.000100", "1699999999.999999") || After("1700000000.0001", "1700000000.000100") {
		t.Fatal("refs with a fraction")
	}
	if !After("120", "99") || After("99", "120") || !After("1", "") {
		t.Fatal("whole refs")
	}
}
