# emote-c64

![A Commodore 64 showing the emote animation](images/emote-c64-screen.gif)

This is a tiny, silly job for a mostly idle Commodore 64: make it sit there
and emote.

`emote-c64` is a full-screen PETSCII animation player for the C64. It normally
loops an idle face with occasional little moods, then reacts when something on
the network pokes a byte into memory. Send `1` and it throws hearts. Send `2`
and it claps. Send `3` and it celebrates. After the reaction, it settles back
into being a nice little desk companion.

The original use case is a Stream Deck button talking to an
[Ultimate 64](https://ultimate64.com/) over its REST API via
[`u64ctl`](https://github.com/carledwards/u64ctl):

```text
Stream Deck button
    -> u64ctl write 0xC000 01       heart
    -> u64ctl write 0xC000 02       clap
    -> u64ctl write 0xC000 03       celebrate

reactions.prg is running on the C64
    -> loops the idle face
    -> watches mailbox byte $C000
    -> plays the matching reaction
    -> floats sprite icons over the screen
    -> returns to idle
```

It is intentionally more fun than useful, but it gives the machine something
to do besides wait at a prompt.

## Build and Run

You need Go. The build uses
[`go6asm`](https://github.com/carledwards/go6asm) through Go modules, so the
assembler is pulled automatically.

```sh
make
```

That produces `reactions.prg`.

Run it on an Ultimate 64:

```sh
u64ctl run -host <U64-IP> reactions.prg
```

Then trigger reactions by writing to the mailbox byte:

```sh
u64ctl write -host <U64-IP> 0xC000 01   # heart
u64ctl write -host <U64-IP> 0xC000 02   # clap
u64ctl write -host <U64-IP> 0xC000 03   # celebrate
```

On a real C64 or in VICE, load it as a normal PRG:

```text
LOAD"REACTIONS.PRG",8,1
RUN
```

Quit with `RUN/STOP` + `RESTORE`.

## Stream Deck

The `streamdeck/` directory has launchers that are ready to bind to buttons.

```sh
cp streamdeck/config.sh.example streamdeck/config.sh
```

Set `U64_HOST` in `streamdeck/config.sh`, then wire buttons in the Stream Deck
app to:

- `streamdeck/heart.command`
- `streamdeck/clap.command`
- `streamdeck/celebrate.command`

Those wrappers call:

```sh
streamdeck/react.sh heart
streamdeck/react.sh clap
streamdeck/react.sh celebrate
```

`u64ctl` needs to be on your `PATH`.

## What It Is Doing

The screen is just text mode. Each animation frame becomes a 40x25 grid of
PETSCII color cells: black cells stay blank, lit cells become solid blocks. No
bitmap mode, no fancy video hardware tricks, just a glowing face made out of
text.

The reaction icons are hardware sprites. When a reaction starts, the program
launches a burst of eight sprites that rise over the face while the background
animation plays underneath.

The C64 program watches a one-byte mailbox at `$C000`. The Ultimate 64 can
write to that address remotely, so anything that can run `u64ctl` can make the
C64 react. Stream Deck buttons are the obvious version, but a shell script,
webhook, chat bot, or another little program could do the same thing.

## GIFs

Source animations live in `assets/`.

| file pattern | role |
| --- | --- |
| `idle_default.gif` | required home loop |
| `idle_*.gif` | extra idle moods, folded in randomly |
| `heart*.gif` | reaction id `1` |
| `clap*.gif` | reaction id `2` |
| `celebrate*.gif` | reaction id `3` |

Preview a generated sequence as ASCII:

```sh
make print SEQ=idle_default
make print SEQ=heart
```

Any GIF can be dropped in, but the generator has to make it fit into a C64.
Frames are downsampled, quantized to a small C64 palette, and encoded as a
keyframe plus deltas so repeated cells do not waste space.

If you need to tune the fit:

```sh
go run ./gen -o frames.bin -sprites sprites.bin \
  -maxvariants 4 -df 32 -rf 75 -vf 50 -blackcut 120 -rw 24 -rh 15
```

The most useful knobs are:

- `-rw` and `-rh`: render the face inside a smaller centered area.
- `-df`: frame budget for the default idle loop.
- `-rf`: frame budget for reaction loops.
- `-vf`: frame budget for idle variants.
- `-blackcut`: snap more dark pixels to black.

Keep `reactions.prg` under about 38 KB so it stays below `$A000`.

## Tests

```sh
make test
```

The tests assemble the program and run player routines in a flat-memory 6502
simulation. They check frame decoding, mailbox triggers, return-to-idle
behavior, sprite burst setup, ignored out-of-range reactions, and the real
generated frame blob.

## Layout

```text
reactions.s      C64 program: frame player, mailbox, idle moods, sprites
assets/          source GIFs
gen/             GIF -> frames.bin and sprites.bin
petscii/         GIF downsampling and C64 color quantization
frames/          frame blob encoding
sprites/         reaction icon sprite bitmaps
sim/             6502 simulation tests
streamdeck/      Stream Deck helpers
images/          README demo media
Makefile         build, preview, test
```
