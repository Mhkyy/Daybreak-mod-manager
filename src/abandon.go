package main

import (
	"bytes"
	"errors"
)

// ---- give up the expedition ---------------------------------------------------
//
// When everybody has fallen to a night boss, the game runs a short script (events 1180 and 1181) that shows
// the defeat and takes the group back to the Roundtable. This mod runs the same steps on request, once every
// player has asked for it: interact and dodge (Y + B) held together for four seconds.

const (
	abandonEffect = 9977201 // what the player's script puts on when the button has been held
	abandonAsk    = 7561    // to 7563: players 1 to 3 agree; shared
	abandonGo     = 7564    // everybody agreed; shared
	abandonMine   = 9419    // this player asked
	abandonAsked  = 77371
	abandonVote   = 77372
	abandonEnd    = 77373
	abandonNews   = 77374
	abandonLog    = 21401 // after the 1200 lines of patchClock
	abandonText   = 9977301
	aliveFlag     = 7005   // to 7007: players 1 to 3 are in the group and standing (never set alone)
	defeatEffect  = 102140 // put on the players by the game's own defeat
)

func patchAbandon(b *build) (err error) {
	const tag = "function Update()\n"
	b.hks, err = replaceOnce(b.hks, tag, `-- [Abandon mod] Hold the interact and dodge buttons (Y + B) together for four seconds to ask to end the expedition.
-- There is no crouch in Nightreign. The game's own script reads how long these two buttons are held.
ABANDON_HOLD_MS = 4000
ABANDON_SENT = FALSE

function ExecAbandon()
    if env(IsCOMPlayer) == TRUE then
        return
    end
    if env(ActionDuration, ACTION_ARM_SP_MOVE) <= 0 or env(ActionDuration, ACTION_ARM_ACTION) <= 0 then
        ABANDON_SENT = FALSE
        return
    end
    if ABANDON_SENT == FALSE and env(ActionDuration, ACTION_ARM_ACTION) >= ABANDON_HOLD_MS and env(ActionDuration, ACTION_ARM_SP_MOVE) >= ABANDON_HOLD_MS then
        ABANDON_SENT = TRUE
        act(AddSpEffect, 9977201)
    end
end

function Update()
    ExecAbandon()
`)
	if err != nil {
		return err
	}
	b.hksChanged = true
	sp, err := b.reg.param("SpEffectParam")
	if err != nil {
		return err
	}
	var row []byte
	for i, id := range sp.ids {
		if id == plainEffect {
			row = bytes.Clone(sp.b[sp.offs[i] : sp.offs[i]+spEffectSize])
		}
	}
	if row == nil {
		return errors.New("cette version de Daybreak a changé ses tables : le mod d'abandon doit être adapté")
	}
	none := uint32(0xffffffff)
	le.PutUint32(row[spIcon:], none)
	le.PutUint32(row[spText1:], none)
	for k := 0; k < 3; k++ {
		le.PutUint32(row[spText2+4*k:], none)
	}
	le.PutUint32(row[8:], 0x3f800000) // lasts one second
	le.PutUint16(row[spCategory:], 20)
	row[spPriority], row[spSave] = 0, 0
	b.addRow("SpEffectParam", abandonEffect, row)
	b.regChanged = true
	for i, s := range []string{"You asked to abandon the expedition. Waiting for your ally (20 s)", "Your ally wants to abandon the expedition. Hold Y + B (Interact + Dodge) for 4 s to agree"} {
		if err := b.addLog(abandonLog+i, abandonText+i, s); err != nil {
			return err
		}
	}

	local := op(2000, 2, 0)
	set := func(f, v int) instr { return op(2003, 66, 0, f, v) }
	share := func(f, v int) instr { return op(2003, 69, 0, f, v) }
	when := func(g, state, f int) instr { return op(3, 0, int8(g), int8(state), int8(0), int8(0), f) }
	join := func(to, g int) instr { return op(0, 0, int8(to), int8(1), int8(g), int8(0)) }
	skip := func(n, state, f int) instr { return op(1003, 1, int8(n), int8(state), int8(0), int8(0), f) }
	stop := func(f int) instr { return op(1003, 2, int8(0), int8(1), int8(0), int8(0), f) }
	wait := func(s float64) instr { return op(1001, 0, s) }
	jump := func(l int) instr { return op(1000, 103, int8(l)) }
	label := func(l int32) instr { return op(1014, l) }
	player := func(skipped, n int) instr { return op(1004, 6, int8(skipped), int8(n)) } // skip lines unless this is player n
	restart, end := op(1000, 4, int8(1)), op(1000, 4, int8(0))
	arena := []int{7515, 7510, 7512, 7513, 7516} // a night boss or Nightlord is on, or the expedition is over
	// alone: one line is skipped
	alone := op(1003, 5, int8(1), int8(4))

	mine := func(v int) []instr { // this player's own flag
		return []instr{alone, jump(4), share(abandonAsk, v), jump(5), label(4),
			player(1, 1), share(abandonAsk, v), player(1, 2), share(abandonAsk+1, v), player(1, 3), share(abandonAsk+2, v), label(5)}
	}
	ask := append([]instr{local, when(0, 1, flagStarted), set(abandonMine, 0)}, mine(0)...)
	ask = append(ask, op(4, 5, int8(0), localPlayer, abandonEffect, int8(1), int8(0), 1.0))
	for _, f := range arena {
		ask = append(ask, skip(2, 0, f), wait(1), restart)
	}
	ask = append(ask, set(abandonMine, 1))
	second := mine(1)
	for i := range second { // labels are used once per event
		switch {
		case second[i].id == 103 && second[i].bank == 1000:
			second[i].args = bytes.Clone(second[i].args)
			second[i].args[0] += 2
		case second[i].bank == 1014:
			second[i].id += 2
		}
	}
	ask = append(ask, second...)
	ask = append(ask, alone, op(2003, 100, abandonLog, 0, 0, -1), op(1, 0, int8(-1), int8(0), int8(0), int8(0), 20.0), when(-1, 1, abandonGo), join(0, -1), wait(2), restart)

	vote := []instr{local, when(0, 1, flagStarted), when(-1, 1, abandonAsk), when(-1, 1, abandonAsk+1), when(-1, 1, abandonAsk+2), join(0, -1), wait(.5), stop(abandonGo)}
	for i := 0; i < 3; i++ { // someone of the group has not asked: look again
		vote = append(vote, skip(2, 0, aliveFlag+i), skip(1, 1, abandonAsk+i), restart)
	}
	for i := 0; i < 3; i++ { // at least one request still stands
		vote = append(vote, skip(1, 0, abandonAsk+i), jump(0))
	}
	vote = append(vote, restart, label(0), share(abandonGo, 1), end)

	over := []instr{local, share(abandonGo, 0), when(0, 1, flagStarted), wait(3), when(0, 1, abandonGo)}
	for _, f := range arena {
		over = append(over, stop(f))
	}
	over = append(over,
		op(2004, 8, localPlayer, defeatEffect),
		set(9017, 1),
		wait(4),
		alone, op(2007, 21, 3000),
		set(7519, 1),
		op(2007, 19, 4010), // the game's defeat banner
		set(7516, 1),
		wait(5),
		set(7001, 1),
		end)

	news := []instr{local, when(0, 1, flagStarted), when(-1, 1, abandonAsk), when(-1, 1, abandonAsk+1), when(-1, 1, abandonAsk+2), join(0, -1), wait(.5),
		skip(1, 1, abandonMine), op(2003, 100, abandonLog+1, 0, 0, -1),
		when(1, 0, abandonAsk), when(1, 0, abandonAsk+1), when(1, 0, abandonAsk+2), join(0, 1), wait(1), restart}

	b.events = append(b.events, event{abandonAsked, ask}, event{abandonVote, vote}, event{abandonEnd, over}, event{abandonNews, news})
	return nil
}
