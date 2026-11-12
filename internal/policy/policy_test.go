package policy

import (
	"strings"
	"testing"
	"time"
)

func TestDecide(t *testing.T) {
	now := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	person := Actor{ID: "you", Name: "You", Kind: Person}
	pipeline := Actor{ID: "ci", Name: "ci", Kind: CI}
	agent := Actor{ID: "bot", Name: "bot", Kind: Agent}
	grants := []Grant{
		{Agent: "bot", Services: []string{"links"}, Actions: []Action{ReleaseStart, Rollback}, Expires: now.Add(time.Hour)},
		{Agent: "bot", Services: []string{"*"}, Actions: []Action{Pause}, Expires: now.Add(-time.Minute)},
		{Agent: "other", Services: []string{"*"}, Actions: []Action{Pause}, Expires: now.Add(time.Hour)},
	}
	cases := []struct {
		name    string
		req     Request
		allowed bool
	}{
		{"a person may do anything", Request{Actor: person, Action: SkipWait, Service: "links"}, true},
		{"a pipeline may push versions", Request{Actor: pipeline, Action: VersionPush, Service: "links"}, true},
		{"a pipeline may not start releases", Request{Actor: pipeline, Action: ReleaseStart, Service: "links"}, false},
		{"an agent may act within its grant", Request{Actor: agent, Action: Rollback, Service: "links", Reason: "errors"}, true},
		{"an agent must give a reason", Request{Actor: agent, Action: Rollback, Service: "links", Reason: "  "}, false},
		{"a grant covers only its services", Request{Actor: agent, Action: Rollback, Service: "shop", Reason: "errors"}, false},
		{"a grant covers only its actions", Request{Actor: agent, Action: Resume, Service: "links", Reason: "fine"}, false},
		{"an expired grant gives nothing", Request{Actor: agent, Action: Pause, Service: "links", Reason: "wait"}, false},
		{"another agent's grant gives nothing", Request{Actor: agent, Action: Pause, Service: "shop", Reason: "wait"}, false},
		{"an agent can never approve", Request{Actor: agent, Action: Approve, Service: "links", Reason: "looks fine"}, false},
		{"an agent can never skip a wait", Request{Actor: agent, Action: SkipWait, Service: "links", Reason: "hurry"}, false},
		{"an agent can never change grants", Request{Actor: agent, Action: GrantCreate, Reason: "need more"}, false},
		{"an agent can never change how a service is released", Request{Actor: agent, Action: Change, Service: "links", Reason: "faster"}, false},
		{"an agent can never read the whole ledger", Request{Actor: agent, Action: LedgerRead, Reason: "audit"}, false},
		{"a pipeline can never read the whole ledger", Request{Actor: pipeline, Action: LedgerRead}, false},
		{"a person may read the whole ledger", Request{Actor: person, Action: LedgerRead}, true},
		{"anyone may look", Request{Actor: agent, Action: Read}, true},
		{"an unknown kind of actor gets nothing", Request{Actor: Actor{Kind: "robot"}, Action: Pause, Service: "links"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := Decide(c.req, grants, now); (err == nil) != c.allowed {
				t.Fatalf("allowed = %v (%v), want %v", err == nil, err, c.allowed)
			}
		})
	}
}

func TestAGrantCannotGiveWhatAgentsMayNeverDo(t *testing.T) {
	now := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	grant := Grant{Agent: "bot", Services: []string{"links"}, Actions: []Action{Approve}, Expires: now.Add(time.Hour)}
	if grant.Validate(now) == nil {
		t.Fatal("a grant to approve was accepted")
	}
	grant.Actions = []Action{Pause}
	grant.Expires = now
	if grant.Validate(now) == nil {
		t.Fatal("a grant that has already expired was accepted")
	}
}

func TestAnActorTiedToServicesMayActOnNoOther(t *testing.T) {
	pipeline := Actor{ID: "gitlab:platform/links", Name: "platform/links pipeline", Kind: CI, Services: []string{"links"}}
	now := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
	if err := Decide(Request{Actor: pipeline, Action: VersionPush, Service: "links"}, nil, now); err != nil {
		t.Fatalf("its own service: %v", err)
	}
	err := Decide(Request{Actor: pipeline, Action: VersionPush, Service: "payments"}, nil, now)
	if err == nil || !strings.Contains(err.Error(), "may only act on links") {
		t.Fatalf("err = %v, want another project's service refused", err)
	}
	if err := Decide(Request{Actor: pipeline, Action: Read, Service: "payments"}, nil, now); err != nil {
		t.Fatalf("reading is open to every actor: %v", err)
	}
}

func TestAnAgentAttachesOnlyAServiceAGrantNames(t *testing.T) {
	now := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	bot := Actor{ID: "bot", Name: "release-agent", Kind: Agent}
	ask := Request{Actor: bot, Action: Attach, Service: "cart", Reason: "the team asked for it"}
	named := Grant{Agent: "bot", Services: []string{"cart"}, Actions: []Action{Attach}, Expires: now.Add(time.Hour)}
	every := Grant{Agent: "bot", Services: []string{"*"}, Actions: []Action{Attach, Pause}, Expires: now.Add(time.Hour)}

	if err := named.Validate(now); err != nil {
		t.Fatalf("a grant to attach was refused: %v", err)
	}
	if err := Decide(ask, nil, now); err == nil {
		t.Fatal("an agent attached a service with no grant")
	}
	if err := Decide(ask, []Grant{every}, now); err == nil {
		t.Fatal("a grant for every service reached a service that doesn't exist yet")
	}
	if err := Decide(ask, []Grant{named}, now); err != nil {
		t.Fatalf("an agent was refused the service its grant names: %v", err)
	}
	silent := ask
	silent.Reason = ""
	if err := Decide(silent, []Grant{named}, now); err == nil {
		t.Fatal("an agent attached a service without saying why")
	}
	// Every service still means every service for what it always did.
	if err := Decide(Request{Actor: bot, Action: Pause, Service: "cart", Reason: "errors rose"}, []Grant{every}, now); err != nil {
		t.Fatalf("a grant for every service no longer lets the agent pause: %v", err)
	}
}

func TestAGrantWithNoEndLastsUntilItIsTakenBack(t *testing.T) {
	now := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	bot := Actor{ID: "bot", Name: "release-agent", Kind: Agent}
	// A grant with no end has to say so: left out by mistake, it is refused.
	mistaken := Grant{Agent: "bot", Services: []string{"links"}, Actions: []Action{Pause}}
	if mistaken.Validate(now) == nil {
		t.Fatal("a grant with no end that doesn't say it is permanent was accepted")
	}
	forever := Grant{Agent: "bot", Services: []string{"links"}, Actions: []Action{Pause}, Permanent: true}
	if err := forever.Validate(now); err != nil {
		t.Fatalf("a permanent grant was refused: %v", err)
	}
	for _, length := range []time.Duration{30 * time.Minute, 91 * 24 * time.Hour} {
		if (Grant{Agent: "bot", Services: []string{"links"}, Actions: []Action{Pause}, Expires: now.Add(length)}).Validate(now) == nil {
			t.Fatalf("a grant of %s was accepted, want between an hour and 90 days", length)
		}
	}
	ask := Request{Actor: bot, Action: Pause, Service: "links", Reason: "errors rose"}
	if err := Decide(ask, []Grant{forever}, now.AddDate(5, 0, 0)); err != nil {
		t.Fatalf("five years on, the grant no longer held: %v", err)
	}
	// It still gives only what it names, and never what no grant can give.
	if err := Decide(Request{Actor: bot, Action: Rollback, Service: "links", Reason: "errors rose"}, []Grant{forever}, now); err == nil {
		t.Fatal("a grant to pause let the agent roll back")
	}
	if err := Decide(Request{Actor: bot, Action: Approve, Service: "links", Reason: "looks fine"}, []Grant{forever}, now); err == nil {
		t.Fatal("a permanent grant let an agent approve")
	}
}
