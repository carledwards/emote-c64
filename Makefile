GO6ASM = go run github.com/carledwards/go6asm/cmd/go6asm

.PHONY: all print test clean

all: reactions.prg

# gen converts the GIFs in assets/ into the PETSCII frame blob (frames.bin)
# and the reaction-icon sprite bitmaps (sprites.bin). Not committed.
frames.bin sprites.bin: gen/main.go gen/placeholders.go frames/frames.go petscii/petscii.go sprites/sprites.go $(wildcard assets/*.gif)
	go run ./gen -o frames.bin -sprites sprites.bin

# Render a sequence as ASCII to eyeball it: make print SEQ=idle
SEQ ?= idle
print:
	go run ./gen -print $(SEQ)

reactions.prg: reactions.s frames.bin sprites.bin
	$(GO6ASM) -prg -o reactions.prg reactions.s frames.bin sprites.bin

# Drive the player on a simulated 6502 and check what it writes to the screen.
test:
	go test ./...

clean:
	rm -f reactions.prg frames.bin sprites.bin
