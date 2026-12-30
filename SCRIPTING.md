# golem Scripting Reference

Script files use the `.gs` extension. Commands are bare keywords — no prefix needed.
For interactive use at the MUD prompt, prefix commands with `@` (e.g. `@alias heal { quaff healing }`).

---

## Comments

```
// This is a comment
```

---

## Variables

```
var name = value
var name = { value with spaces }
var name              // show current value
var                   // show all variables
```

Variables expand anywhere with `$name` or `${name}`:
```
var weapon = spellsword
echo My weapon is $weapon
get $weapon backpack
```

### Built-in variables

| Variable | Value |
|----------|-------|
| `$_last` | The last command you typed at the prompt (updated automatically; excludes `@` script commands) |

Useful for repeating the last command from a keybind:
```
bind kp5 { $_last }
```

---

## Aliases

Aliases expand when you type the command name at the prompt.
`$1`–`$9` are positional arguments; `$0` is all arguments joined.

```
alias heal { quaff healing }
alias rep  { remove $1; repair $1; wear $1 }
alias gi   { get $1 corpse }

unalias heal
alias              // show all aliases (or: @show aliases)
```

Example usage: typing `rep shield` runs `remove shield; repair shield; wear shield`.

Multi-line bodies use a block — `} else {` must be on the same line as the closing `}`:

```
alias attack {
    if $in_combat == 0 {
        echo Not in combat!
    } else {
        cast 'magic missile'
        bash $enemy
    }
}
```

---

## Triggers

Triggers fire automatically when the server sends matching text.
Use `*` as a wildcard; captures become `$1`, `$2`, etc. in the body. `$0` is the full match.
`^` and `$` anchor to line start/end.

```
trigger { You feel rested and ready. } {
    cast 'haste'
}

trigger { ^* sends you sprawling.$ } {
    stand
}

trigger { You receive * experience points. } {
    get all corpse
}

trigger { * hits you for * damage. } {
    echo $1 hit me for $2 damage!
} 5                    // optional priority (higher fires first)

untrigger { You feel rested and ready. }
trigger                // show all triggers
```

### Regex triggers

Add the `regex` keyword to use a full [regexp2](https://github.com/dlclark/regexp2) pattern
(.NET-compatible syntax) instead of glob wildcards. Capture groups become `$1`, `$2`, etc.

```
trigger regex { ^([A-Z][a-zA-Z]+)\s+- } {
    echo Player spotted: $1
}

trigger regex { ^(\w+) hits you for (\d+) damage\.$  } {
    echo $1 hit me for $2!
}
```

Use regex when glob wildcards are too broad. For example, `^* - *` would match MOTD bullet
points like `| - New feature`, while `^([A-Z][a-zA-Z]+)\s+-` only matches lines starting
with a capitalized word (player names).

`untrigger` works the same way for both — pass the exact pattern string:
```
untrigger { ^([A-Z][a-zA-Z]+)\s+- }
```

---

## Control Flow

`else` and `elseif` must appear on the same line as the closing `}`.

```
if $counter == 0 {
    echo Starting fresh.
} elseif $counter < 10 {
    echo Getting there: $counter
} else {
    echo Done!
}
```

Supported operators: `==`, `!=`, `<`, `>`, `<=`, `>=`

String comparison works too:
```
if $mode == aggressive {
    echo Aggressive mode active.
}
```

---

## Math

```
math counter = $counter + 1
math damage  = $base * 2 + $bonus
math percent = ($hp / $maxhp) * 100
```

Operators: `+`, `-`, `*`, `/`, `%` (modulo). Parentheses supported.
Result is stored as an integer when there is no fractional part.

---

## Lists

Lists are ordered arrays, separate from scalar variables.

```
list buffs create
list buffs add { cast 'shield' }
list buffs add { cast 'haste' }
list buffs add { cast 'stoneskin' }
list buffs add { cast 'sanctuary' } 50   // optional priority, see below
list buffs pop next                  // remove the top item, store it in $next
list buffs remove { cast 'haste' }       // remove first matching item
list buffs size count                // stores size in $count
list buffs clear
list buffs                           // show contents
```

### Priorities and queues

Every item has a priority from 1 to 99. As with triggers, **higher comes
first**. An item added without a priority gets 1, the lowest, so it goes to the
end of the list; a list where nothing has a priority is a plain
first-in-first-out queue.

```
list todo add { rest }                 // priority 1
list todo add { cast 'heal' } 99       // jumps to the top
list todo add { cast 'shield' } 50
list todo add { cast 'haste' } 50      // same priority: stays behind shield
list todo                              // [cast 'heal' (99), cast 'shield' (50), cast 'haste' (50), rest (1)]
```

- Items with the same priority keep the order they were added in.
- The priority goes after the closing brace, so the value must be in
  `{ braces }`. Without braces a trailing number is part of the value:
  `list path add north 2` adds the item `north 2`.
- The priority can be a variable: `list todo add { flee } $urgency`.
- A priority outside 1–99 is an error and nothing is added.
- To change an item's priority, `remove` it and `add` it again.

`pop` takes the top item off the list, which is how a list works as a queue:

```
list todo pop next       // $next = cast 'heal', and it is gone from the list
list todo pop            // no variable: just shows the item removed
```

Popping an empty list sets the variable to an empty value. Check the size first
when it matters:

```
alias next {
    list todo size left
    if $left == 0 {
        echo Nothing queued.
    } else {
        list todo pop cmd
        $cmd
    }
}
```

`foreach`, `remove` and `size` work the same on a list with priorities;
`foreach` walks it from the top item down.

Iterate with `foreach`:

```
foreach $buffs spell {
    echo Casting: $spell
    $spell
}
```

Use `break` to exit the loop early:

```
foreach $buffs spell {
    if $spell == stop {
        break
    }
    $spell
}
```

`break` also works inside `repeat`.

---

## Highlights

Color-match lines from the server. Pattern syntax is the same as triggers (`*` wildcard, `^`/`$` anchors). Color comes first, pattern second.

```
highlight { red } { * sends you sprawling. }
highlight { bred } { ^* deals you a critical blow!$ }
highlight { byellow } { * resists your * spell! }
highlight { bmagenta } { You feel your health draining! }

unhighlight { * sends you sprawling. }
highlight                                // show all highlights
```

**Colors:** `black red green yellow blue magenta cyan white`
and their bright variants: `bblack bred bgreen byellow bblue bmagenta bcyan bwhite`

**Blink** can be combined with any color, or used alone:

```
highlight { blink bred } { You fall flat on your ass. }
highlight { blink byellow } { You feel more competent in your * ability. }
highlight { blink } { *** URGENT *** }
```

---

## Keybinds

Bind keys to script actions. The action body runs exactly like an alias or trigger body.

```
bind kp8 { n }          // numpad 8 → north
bind kp2 { s }          // numpad 2 → south
bind kp6 { e }          // numpad 6 → east
bind kp4 { w }          // numpad 4 → west
bind kp9 { u }          // numpad 9 → up
bind kp3 { d }          // numpad 3 → down
bind kp7 { recall }
bind kp1 { flee }
bind kp5 { look }
bind kp+ { cast 'fireball' }
bind kp- { get all corpse }
bind kp0 { scan }
bind kp* { inventory }
bind kp. { flee }

bind f1  { cast 'magic missile' }
bind f5  { quaff healing }

bind alt+h { quaff healing }
bind alt+a { bash $target }

unbind kp1            // remove a binding
bind                  // show all bindings
```

**Repeat last command** — bind a key to re-send whatever you typed most recently:
```
bind kp5 { $_last }
```

**Numpad:** `kp0`–`kp9`, `kp.`, `kp+`, `kp-`, `kp*`, `kp/`

**Function keys:** `f1`–`f12`

**Special keys:** `home`, `end`, `ins`, `del`, `printscreen`

**Alt combos:** `alt+` followed by any of the above, or `alt+a`–`alt+z` / `alt+0`–`alt+9`

The action body can contain any script commands, including variables and conditionals:

```
bind kp5 {
    if $in_combat == 1 {
        bash $target
    } else {
        look
    }
}
```

> **Note:** Binding `home`, `end`, `ins`, or `del` overrides their normal input-field behaviour
> (cursor movement / character deletion) for as long as the bind is active.

---

## Repeat

Run a block a fixed number of times.

```
repeat 5 { cast 'magic missile' }

repeat 3 {
    shoot arrow
    wait 1
}
```

The count can be a variable:
```
var arrows = 4
repeat $arrows { shoot arrow }
```

**Shorthand at the prompt** — prefix with `#count` to repeat any command without `@repeat`:

```
#5 quaff healing        // quaff healing 5 times
#10 shoot arrow         // shoot arrow 10 times
#3 cast 'fireball'      // cast fireball 3 times
```

This works at the prompt only. Inside scripts, use the full `repeat N { ... }` form.

---

## Literal send

Normally a line typed at the prompt is processed before being sent: `;` splits it
into separate commands, aliases expand, and `$vars` are substituted. To send a line
to the MUD **exactly as typed**, prefix it with a backtick `` ` ``:

```
`say meet me at the gate; bring 500 gold and $50 cash
```

Everything after the backtick is sent verbatim — no `;` splitting, no alias
expansion, no `$var` substitution, no fastwalk. Use it for chat, passwords, or any
text that happens to contain `;` or `$`.

This works at the prompt only.

---

## Gag

Suppress server output from being displayed while triggers still fire normally.
Useful for sending probe commands whose output you only want to process silently.

```
gag on     // hide server lines from the terminal
gag off    // restore normal display
```

Example — silently check room contents and react via trigger:

```
trigger { ^A wandering merchant is here.$ } {
    gag off
    var merchant_here = 1
}
trigger { ^\[Exits: } {
    gag off
}
gag on
look
```

---

## Windows

Side windows split the screen: the main terminal stays on the left and each
window you create stacks vertically on the right. Use them to pull chat
channels, tells, or anything else out of the main scroll.

```
capture clan             // inside a trigger: move the matching line to window "clan"
capture clan keep        // copy it there, and leave it in the main terminal too
window clan              // open an empty window
window clan {some text}  // print your own text to a window
unwindow clan            // close a window
```

A window is created the first time something is sent to it. Names may use
letters, digits, `-` and `_`.

`capture` only works inside a trigger body, and acts on the line that fired the
trigger. The line keeps its colours and highlights.

Example — send clan chat and tells to their own windows:

```
trigger { ^[*] * tells the clan, '*' } { capture clan }
trigger { ^You tell the clan, '*' }    { capture clan }
trigger { ^* tells you, '*' }          { capture tells keep; bell }
```

When a line is moved (no `keep`), the prompt the server sends straight after it
is hidden as well, so the main terminal isn't left with a stack of repeated
prompts. Triggers still fire on the hidden prompt.

Drag the divider to resize the window column; the width is remembered. Each
window has `clear` and close buttons — a closed window reopens when its next
line arrives.

---

## Path

Load an ordered list of commands and walk through them one step at a time.
Pairs naturally with a timer to auto-advance when a room is clear.

```
path load { n;n;e;s;w;s }
path walk               // execute next step (call from a timer or trigger)
path back               // put the last step back, without sending anything
path back 3             // put the last 3 steps back
path reset              // go back to step 1 without clearing
path clear              // clear path, position, and end action
path onend { body }     // action to run when the last step is reached
path                    // show current position / total steps
```

Each `path walk` call executes exactly one step. When the path is exhausted the
`onend` action fires once (or `[path] end of path` is echoed if no action is set).

### When a step is blocked

`path walk` counts a step as taken as soon as it is sent. If the MUD refuses the
move (you are fighting, a door is closed), the path is then one step ahead of
where you really are. `path back` moves the position back one step so the next
`path walk` sends the blocked step again. It sends nothing itself and stops at
the start of the path.

Tie it to the messages that block you:

```
trigger { No way!  You are still fighting! } { path back }
trigger { The * seems to be closed. }        { path back }
```

---

## Timers & Delays

```
timer a_timer { n } 3              // run 'n' every 3 seconds
untimer a_timer                    // stop it

delay 5 { do something }                  // run once after 5 seconds
```

---

## Bell

Plays an alert sound. With no argument it uses the sound configured in Settings.

```
bell                    // play configured default
bell ping               // sonar ping
bell alert              // siren (two-cycle sweep)
bell chime              // two-note ascending chime
bell blip               // short subtle blip
bell bell               // warm bell tone
bell none               // silence (suppress)
```

Useful in triggers to get your attention:

```
trigger { You are hungry. } {
    bell chime
    echo -- EAT SOMETHING --
}

trigger { * nearly kills you! } {
    bell alert
    flee
}
```

The default bell sound is set in the **Settings (⚙) dialog** and applies to bare `bell` calls. Named sounds always play that specific tone regardless of the setting.

---

## Fastwalk

Type a compact direction string to move multiple rooms at once. The format is an
**optional count followed by a direction** — no spaces. At least one digit is required
(to avoid matching ordinary MUD words).

```
3n          // north 3 times
2s4e        // south 2, east 4
7e10n2e7n   // east 7, north 10, east 2, north 7
2u1d        // up 2, down 1
2ne1sw      // northeast 2, southwest 1
s           // NOT fastwalk — no digit, sent as-is
```

Supported directions: `n` `s` `e` `w` `u` `d`

Fastwalk strings work anywhere you can type a direction — prompt, aliases, and
trigger actions. Each direction is sent to the MUD as a separate command.

---

## GMCP

GMCP is extra game data (room, vitals and so on) that the server sends
alongside the normal text. Whether Golem accepts it is a saved setting: the
**GMCP** checkbox on each character, and the one in Settings for quick
connects. Both are on by default and apply from the next connect.

These commands change the current connection only:

```
gmcp off     // tell the server to stop sending GMCP
gmcp on      // ask the server to start again
gmcp show    // print each GMCP message as it arrives, e.g. [GMCP] Room.Info {...}
gmcp hide    // stop printing them (the default) — the data still arrives
```

`gmcp on` only works if the server supports GMCP; when it agrees you will see
`[GMCP] enabled`. Put `gmcp show` in your startup script if you always want to
see the messages.

### Reacting to GMCP messages

`gmcp <Package> { action }` runs the action every time the server sends that
message. Inside the action, `$gmcp.<field>` reads a field of the message.

```
gmcp Comm.Channel.Text {
    window $gmcp.channel {$gmcp.talker: $gmcp.text}
}

gmcp Char.Vitals {
    if $gmcp.hp < 200 { bell alert }
}
```

- `gmcp Char { ... }` also fires for everything below it (`Char.Vitals`,
  `Char.Status`, ...), and `gmcp * { ... }` fires for every message.
  `$gmcp_package` holds the name of the message being handled.
- Defining a handler for the same package again replaces it.
  `ungmcp Room.Info` removes one. `show gmcp` lists your handlers and the
  packages the server has sent so far.
- Every matching handler runs, unlike triggers, where only one fires per line.
- Field names depend on the server. Use `gmcp show` to see what it sends.

GMCP data arrives in addition to the normal text, so a channel line still
appears in the main terminal unless the server leaves it out or a trigger
moves it with `capture`.

### Reading GMCP data anywhere

Golem remembers the latest message of every package, so any alias, trigger or
timer can read it by its full name:

```
alias hp { echo $gmcp.Char.Vitals.hp of $gmcp.Char.Vitals.maxhp }

trigger { ^You are hungry. } {
    if $gmcp.Char.Vitals.hp > 500 { eat bread }
}
```

| You write | You get |
|-----------|---------|
| `$gmcp.Room.Info.name` | a field |
| `$gmcp.Room.Info.exits.n` | a field inside a field |
| `$gmcp.Group.Info.members.count` | how many items a list has |
| `$gmcp.Group.Info.members.2.name` | a field of the second item (lists count from 1) |
| `$gmcp.Room.Info.exits` | the whole value, as JSON |
| `${gmcp.Char.Vitals.hp}hp` | braces separate it from the text that follows |

Anything the server has not sent is empty text. True/false values read as
`true` and `false`.

### Health bars

Golem can draw health bars across the top of the terminal from the GMCP data:
your name with a bar showing the percentage of hit points you have left, and
optionally one for each member of your group.

```
bars me      // a bar for you
bars group   // you and everyone grouped with you
bars off     // no bars
bars         // say which is set
```

The usual choice lives in Settings → Health bars; the `bars` command changes it
for the current session, so a character's startup script can pick its own.

- The bar is green above 50%, yellow above 25% and red below that. Hover over
  it for the exact numbers.
- Your own bar updates the moment your hit points change. Group members update
  every few seconds, which is how often the server sends them.
- A ★ marks the group leader, and members who are not in your room are dimmed.
- Bars need GMCP. With GMCP off, or on a server without it, nothing is shown.

---

## Miscellaneous

```
echo Hello, $name!                  // print to screen (no send)
send { kill wolf }                  // send text to MUD explicitly
read combat.gs                      // load and run another script file
show aliases                        // show aliases / triggers / variables
show triggers
show vars
show gmcp                           // GMCP handlers and packages received
bars                                // which health-bar mode is set
```

---

## Loading Scripts

Scripts can be loaded three ways:

**Settings** — set a startup script path in the Settings (⚙) dialog.
It loads automatically every time you connect.

**In-game** — type `@read myfile.gs` at any time while connected.

**From another script** — use the `read` command:
```
read combat.gs
read movement.gs
```

### Saving as you go

Put `@write` in front of a command and a script file after it to run the
command now *and* append it to that file, so it is still there next session:

```
@write trigger { ^You are hungry. } { eat bread } combat.gs
@write alias k { kill $1 } combat.gs
@write highlight { cyan } { Crypt } combat.gs
```

The last word must be an existing `.gs` file. Everything between `@write` and
the file name is saved exactly as typed.

`@write` is cautious. In each of these cases it tells you why and does nothing —
the command is not run and the file is not touched:

- **The file does not exist.** That is usually a typo, so `@write` never creates
  files; make a new script file yourself first.
- **It is already defined.** If an alias, trigger, highlight, keybind or timer
  with the same name or pattern is loaded, `@write` shows you the existing one.
  Edit the script file instead, or remove the old one (`untrigger`, `unalias`, …)
  and write it again. Variables are not checked: `@write var target = orc combat.gs`
  always goes through.
- **The command has an error**, such as an invalid regex.

Only an exact match counts as "already defined". Two different trigger patterns
that happen to match the same line are not detected.

`@write` works only when typed at the prompt.

### Starting clean

`@read` adds to whatever is already loaded. To clear out the old script first,
type one of these at the prompt:

```
@reload              // clear everything, then re-read your startup script
@reload other.gs     // clear everything, then read other.gs instead
@reset               // clear everything and load nothing
```

"Everything" is all aliases, triggers, highlights, variables, lists, keybinds,
timers and the loaded path. Side windows stay open. If the file named in
`@reload other.gs` cannot be found, nothing is cleared.

These three work only when typed at the prompt, not from inside a script.

### Path resolution

Scripts live in a `scripts\` folder next to the golem executable:

```
C:\golem\
  golem.exe
  scripts\
    init.gs
    combat.gs
    movement.gs
```

| Path form              | Resolves to                          |
|------------------------|--------------------------------------|
| `init.gs`              | `<install dir>\scripts\init.gs`      |
| `combat\spells.gs`     | `<install dir>\scripts\combat\spells.gs` |
| `~/myfile.gs`          | `C:\Users\you\myfile.gs`             |
| `C:\custom\x.gs`       | `C:\custom\x.gs` (unchanged)         |

Bare and relative paths always anchor to the `scripts\` folder next to the exe,
so the installation is fully self-contained regardless of where golem is launched from.

---

## Quick Conversion from TinTin++

| TinTin++                    | golem                              |
|-----------------------------|------------------------------------|
| `#nop comment`              | `// comment`                       |
| `#alias {rep} {body}`       | `alias rep { body }`               |
| `#action {pattern} {body}`  | `trigger { pattern } { body }`     |
| `#var {name} {value}`       | `var name = value`                 |
| `#math {x} {expr}`          | `math x = expr`                    |
| `#if {cond} {a} {b}`        | `if cond { a } else { b }`         |
| `#tick {name} {body} {sec}` | `timer name { body } sec`          |
| `#untick name`              | `untimer name`                     |
| `#delay {sec} {body}`       | `delay sec { body }`               |
| `#showme text`              | `echo text`                        |
| `#5 command`                | `#5 command` ✓ (works natively)    |
| `%1 %2` in alias body       | `$1 $2`                            |
| `%0` (full match)           | `$0`                               |
| `%*` wildcard in pattern    | `*`                                |
| `#read file`                | `read file`                        |
| `#macro {\eO*} {body}`      | `bind kp* { body }`                |
