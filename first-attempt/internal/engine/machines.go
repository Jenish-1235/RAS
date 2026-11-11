package engine

import (
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/Jenish-1235/ras/first-attempt/internal/policy"
	"github.com/Jenish-1235/ras/first-attempt/pkg/driver"
)

// inviteFor is how long a machine has to use its permission to join.
const inviteFor = 15 * time.Minute

// sha256Hex is the SHA-256 of a token or a code, as RAS keeps it.
var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Machine is one machine of a target made of machines. RAS knows it by the
// SHA-256 of a token that only the machine holds.
type Machine struct {
	ID          string `json:"id"`
	Target      string `json:"target"`
	TokenSHA256 string `json:"tokenSha256"`
}

// Invite is one machine's permission to join a target, used once and soon.
// RAS keeps the SHA-256 of its code and never the code.
type Invite struct {
	CodeSHA256 string    `json:"codeSha256"`
	Target     string    `json:"target"`
	Name       string    `json:"name,omitempty"` // what the machine will be called; RAS picks when left out
	Expires    time.Time `json:"expires"`
	By         string    `json:"by"`
}

// Invite lets one machine join target within the next quarter of an hour.
// The caller made the code and passes its SHA-256: whoever holds the code
// may join once, so it is given to the machine and to nobody else.
func (e *Engine) Invite(actor policy.Actor, target, name, codeSHA256 string, now time.Time) (Invite, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.allow(actor, policy.HostInvite, "", "", now); err != nil {
		return Invite{}, err
	}
	_, machines := e.cfg.Drivers[target].(driver.Inventory)
	switch {
	case !machines:
		return Invite{}, invalid("%q isn't a target made of machines, so no machine can join it.", target)
	case !sha256Hex.MatchString(codeSHA256):
		return Invite{}, invalid("A join code is kept as its SHA-256.")
	case name != "" && !shortName.MatchString(name):
		return Invite{}, invalid("%q can't be a machine's name. Use lower-case letters, digits and dashes.", name)
	case name != "" && e.named(name, now):
		return Invite{}, invalid("A machine called %s already belongs to RAS, or is about to.", name)
	}
	invite := Invite{CodeSHA256: codeSHA256, Target: target, Name: name, Expires: now.Add(inviteFor), By: actor.ID}
	summary := fmt.Sprintf("%s let one machine join %s within %d minutes.", actor.Name, target, int(inviteFor.Minutes()))
	return invite, e.emit(now, evHostInvited, actor.ID, "", "", summary, payload{Invite: &invite})
}

// Join makes the machine that holds a join code part of the code's target.
// The machine made its own token and passes only the SHA-256: RAS never
// holds a token. A code works once.
func (e *Engine) Join(codeSHA256, tokenSHA256 string, now time.Time) (Machine, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	i := slices.IndexFunc(e.state.invites, func(invite Invite) bool { return invite.CodeSHA256 == codeSHA256 })
	switch {
	case i < 0 || !now.Before(e.state.invites[i].Expires):
		return Machine{}, invalid("That join code isn't good: it was used, it ran out, or it never was one. Make a new one with `ras host add`.")
	case !sha256Hex.MatchString(tokenSHA256):
		return Machine{}, invalid("A machine's token is kept as its SHA-256.")
	}
	if _, taken := e.machine(tokenSHA256); taken {
		return Machine{}, invalid("A machine with that token already belongs to RAS.")
	}
	invite := e.state.invites[i]
	machine := Machine{ID: invite.Name, Target: invite.Target, TokenSHA256: tokenSHA256}
	for n := 1; machine.ID == ""; n++ {
		if id := fmt.Sprintf("%s-%d", invite.Target, n); !e.named(id, now) {
			machine.ID = id
		}
	}
	summary := fmt.Sprintf("%s joined %s, with the code %s made.", machine.ID, machine.Target, e.names[invite.By])
	return machine, e.emit(now, evHostJoined, machine.ID, "", "", summary, payload{Machine: &machine, Code: codeSHA256})
}

// Machine returns the machine that holds the token with this SHA-256.
func (e *Engine) Machine(tokenSHA256 string) (Machine, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.machine(tokenSHA256)
}

// machine is Machine for a caller that holds mu.
func (e *Engine) machine(tokenSHA256 string) (Machine, bool) {
	for _, m := range slices.Concat(e.cfg.Machines, e.state.machines) {
		if m.TokenSHA256 == tokenSHA256 {
			return m, true
		}
	}
	return Machine{}, false
}

// named reports whether a machine has this name, or an invite that can
// still be used promises it. The caller holds mu.
func (e *Engine) named(id string, now time.Time) bool {
	return slices.ContainsFunc(slices.Concat(e.cfg.Machines, e.state.machines), func(m Machine) bool { return m.ID == id }) ||
		slices.ContainsFunc(e.state.invites, func(i Invite) bool { return i.Name == id && now.Before(i.Expires) })
}
