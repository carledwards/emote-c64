; ============================================================================
; reactions.s — a PETSCII "reactions" player with a sprite overlay (C64)
; ============================================================================
;
; A full-screen animation player. It loops an idle face (converted from GIFs at
; build time) and now and then folds in a random idle "mood"; when a trigger
; byte in memory changes it switches the background to that reaction's track
; for a couple of loops, launches a burst of hardware sprites (heart / clap /
; sparkle) floating up over the screen, then returns to idle.
;
; SEQUENCES come from frames.bin (.incbin), built by `go run ./gen`:
;     0           idle_default     home animation (most time spent here)
;     1 heart  2 clap  3 celebrate  reactions (mailbox ids 1..3)
;     4..         idle variants     blink/cry/... folded in at random
;
; Each frame is drawn over a cursor that starts at the top-left screen cell.
; A keyframe carries 1000 raw color bytes (defines every cell, so no clear and
; no black flash on loop); a delta carries gap-coded (advance,color) cells.
; color 0 = space (black); else a solid block ($A0) in that color. SPRITE
; bitmaps come from sprites.bin (also .incbin).
;
; DRIVEN BY a one-byte MAILBOX at $C000 (free RAM): write 1=heart, 2=clap,
; 3=celebrate. The loop polls it every pass and zeroes it once consumed.
;
;     make ; u64ctl run -host <U64-IP> reactions.prg
;     u64ctl write -host <U64-IP> 0xC000 01
;
; Quit on the C64 with RUN/STOP + RESTORE.
; ============================================================================

.org $0801

; ---- BASIC stub:  10 SYS 2061  -------------------------------------------
        .word basicend
        .word 10
        .byte $9e
        .byte "2061"            ; -> $080D
        .byte 0
basicend:
        .word 0

; ---- constants ------------------------------------------------------------
MAILBOX  = $c000                ; trigger byte: 0 = idle, 1..3 = reaction id
JIFFY    = $a2                  ; KERNAL jiffy clock low byte (ticks 60/s)
VEC_LO   = $0314                ; IRQ vector low/high
VEC_HI   = $0315
KERNAL_IRQ = $ea31              ; stock IRQ continuation
BLNSW    = $cc                  ; cursor-blink enable (nonzero = off)
COLOROFF = $d4                  ; color RAM hi-byte = screen hi-byte + $D4
NREACT   = 3                    ; mailbox ids 1..NREACT are reactions
VFIRST   = 4                    ; first idle-variant sequence index
IDLEMIN  = 6                    ; min idle_default loops before a variant
IDLEMASK = $0f                  ; extra random loops mask (so 6..21)

; zero-page pointers (free for user programs)
SRC      = $fb                  ; frame-data read pointer  ($FB/$FC)
DST      = $fd                  ; screen/color write cursor ($FD/$FE)

; ---- sprite (reaction overlay) constants ----------------------------------
SPRDST    = $0340
SPRBLOCK0 = SPRDST / 64
SPRPTR    = $07f8
VSPRX0    = $d000
VSPRMSB   = $d010
VSPREN    = $d015
VSPRYEXP  = $d017
VSPRMC    = $d01c
VSPRXEXP  = $d01d
VSPRCOL0  = $d027
SPEED     = 2
START_Y   = 230
TOP_Y     = 46

; ---- entry point at $080D (SYS 2061) -------------------------------------
main:
        jsr setup
mainloop:
        jsr advanceRng          ; keep the LFSR churning for entropy
        jsr pollMailbox
        lda JIFFY
        cmp lastJiffy
        beq mainloop            ; same jiffy — keep polling
        sta lastJiffy
        dec delayCtr
        bne mainloop
        jsr advanceFrame        ; time for the next background frame
        jmp mainloop

; ---- IRQ handler: step the sprite overlay every frame, then chain ---------
; Sprites are driven here (a steady 60 Hz) rather than in the main loop, so a
; slow background render can never starve their motion.
irqHandler:
        jsr stepBurst
        jmp KERNAL_IRQ

; ---- setup ----------------------------------------------------------------
setup:
        lda #0
        sta $d020
        sta $d021
        sta VSPREN
        sta VSPRMSB
        sta VSPRYEXP
        sta VSPRMC
        sta VSPRXEXP
        lda #$ff
        sta BLNSW

        ldx #0                  ; copy the 3 icon bitmaps into VIC RAM
copyspr:
        lda spriteSrc,x
        sta SPRDST,x
        inx
        cpx #192
        bne copyspr

        ldx #7                  ; mark all sprites inactive
        lda #0
clractive:
        sta sp_active,x
        dex
        bpl clractive

        lda JIFFY               ; seed the RNG (nonzero)
        ora #1
        sta rng

        jsr newIdleCount        ; random run length before the first variant
        lda #0
        jsr switchSeq           ; sequence 0 = idle_default

        sei                     ; install our IRQ handler (drives the sprites)
        lda #<irqHandler
        sta VEC_LO
        lda #>irqHandler
        sta VEC_HI
        cli

        lda JIFFY
        sta lastJiffy
        rts

; ---- pollMailbox: a nonzero, in-range reaction id fires track + sprites ----
pollMailbox:
        lda MAILBOX
        beq pmDone
        cmp #NREACT+1
        bcs pmAck               ; only 1..NREACT are valid
        pha
        jsr switchSeq           ; A = id -> background track
        pla
        jsr startBurst          ; A = id -> sprite burst
pmAck:
        lda #0
        sta MAILBOX
pmDone:
        rts

; ---- switchSeq: begin playing sequence id in A ---------------------------
switchSeq:
        sta curSeq
        asl
        asl
        tay
        lda framedata+1,y       ; frameCount
        sta frameCount
        lda framedata+2,y       ; loopCount
        sta loopCount
        clc
        lda framedata+3,y       ; start offset low
        adc #<framedata
        sta SRC
        sta seqStartLo
        lda framedata+4,y       ; start offset high
        adc #>framedata
        sta SRC+1
        sta seqStartHi
        lda #0
        sta frameIdx
        sta loopsDone
        jsr stepFrame
        rts

; ---- advanceFrame: decide what to show next, then render it --------------
advanceFrame:
        lda frameIdx
        cmp frameCount
        bcc afRender            ; frames remain in this loop
        inc loopsDone
        lda loopCount
        beq afRewind            ; 0 = loop forever
        lda loopsDone
        cmp loopCount
        bcc afRewind            ; more loops to play
        jsr onSeqEnd            ; sequence done -> decide next
        rts
afRewind:
        lda seqStartLo
        sta SRC
        lda seqStartHi
        sta SRC+1
        lda #0
        sta frameIdx
afRender:
        jsr stepFrame
        rts

; ---- onSeqEnd: pick the next sequence when one finishes ------------------
; idle_default folds in a random variant after a random run; everything else
; returns to idle_default.
onSeqEnd:
        lda curSeq
        bne oseHome             ; reaction or variant -> home
        dec idleLoopsLeft
        beq oseFold
        lda #0                  ; keep looping idle_default
        jsr switchSeq
        rts
oseFold:
        jsr pickVariant         ; A = a variant index (or 0 if none)
        jsr switchSeq
        rts
oseHome:
        jsr newIdleCount
        lda #0
        jsr switchSeq
        rts

; ---- newIdleCount: idleLoopsLeft = IDLEMIN + (rng & IDLEMASK) -------------
newIdleCount:
        jsr advanceRng
        lda rng
        and #IDLEMASK
        clc
        adc #IDLEMIN
        sta idleLoopsLeft
        rts

; ---- pickVariant: A = random idle-variant index, or 0 if there are none --
pickVariant:
        lda framedata           ; numSeq
        sec
        sbc #VFIRST             ; numVariants
        beq pvNone
        sta nVar
        jsr advanceRng
        lda rng
pvMod:
        cmp nVar                ; A = rng mod nVar
        bcc pvDone
        sbc nVar
        jmp pvMod
pvDone:
        clc
        adc #VFIRST
        rts
pvNone:
        lda #0
        rts

; ---- advanceRng: 8-bit maximal LFSR (tap $1D) ----------------------------
advanceRng:
        lda rng
        asl
        bcc arNoEor
        eor #$1d
arNoEor:
        sta rng
        bne arRet
        lda #$1d                ; never lock at 0
        sta rng
arRet:
        rts

; ---- stepFrame: render the frame at SRC and advance the index ------------
stepFrame:
        jsr renderFrame
        lda frDelay
        sta delayCtr
        inc frameIdx
        rts

; ---- renderFrame: draw the frame at SRC over the screen ------------------
; Header: full(1), delay(1). full -> 1000 raw colors; delta -> count(2) then
; gap-coded (advance,color) cells. Cursor (DST) starts at the top-left cell.
renderFrame:
        jsr readSrc
        sta fullFlag
        jsr readSrc
        sta frDelay
        lda #$00                ; cursor -> $0400
        sta DST
        lda #$04
        sta DST+1
        lda fullFlag
        beq rfDelta

        ; ---- fast keyframe: 1000 color bytes -> color RAM + screen codes ----
        ; The color byte IS the color-RAM value; the screen code is $20 (space)
        ; for color 0 else $A0 (block). Four unrolled page blocks keep it to a
        ; tight Y-indexed loop instead of a jsr per cell.
        ldy #0
kf0:    lda (SRC),y
        sta $d800,y
        ldx #$20
        cmp #1
        bcc kf0s
        ldx #$a0
kf0s:   txa
        sta $0400,y
        iny
        bne kf0
        inc SRC+1
        ldy #0
kf1:    lda (SRC),y
        sta $d900,y
        ldx #$20
        cmp #1
        bcc kf1s
        ldx #$a0
kf1s:   txa
        sta $0500,y
        iny
        bne kf1
        inc SRC+1
        ldy #0
kf2:    lda (SRC),y
        sta $da00,y
        ldx #$20
        cmp #1
        bcc kf2s
        ldx #$a0
kf2s:   txa
        sta $0600,y
        iny
        bne kf2
        inc SRC+1
        ldy #0
kf3:    lda (SRC),y
        sta $db00,y
        ldx #$20
        cmp #1
        bcc kf3s
        ldx #$a0
kf3s:   txa
        sta $0700,y
        iny
        cpy #232               ; last block is 232 cells ($07E7 / $DBE7)
        bne kf3
        lda SRC                ; advance SRC past those 232 bytes -> next frame
        clc
        adc #232
        sta SRC
        bcc kfNoInc
        inc SRC+1
kfNoInc:
        jmp rfDone

; ---- delta: gap-coded changed cells, fully inlined (no jsr per cell) ------
; Y stays 0 throughout; SRC walks the frame data, DST is the screen cursor.
; The hot loop (gap -> color -> write -> count) is the cost of a busy frame,
; so everything here is straight-line.
rfDelta:
        ldy #0
        lda (SRC),y             ; count low
        inc SRC
        bne rfdCl
        inc SRC+1
rfdCl:
        sta cntLo
        lda (SRC),y             ; count high
        inc SRC
        bne rfdCh
        inc SRC+1
rfdCh:
        sta cntHi
        ora cntLo
        beq rfDone              ; nothing changed

rfGap:
        lda (SRC),y             ; gap byte
        inc SRC
        bne rfgC
        inc SRC+1
rfgC:
        cmp #255                ; 255 -> advance 255 and read another gap
        bne rfGapAdd
        lda DST
        clc
        adc #255
        sta DST
        lda DST+1
        adc #0
        sta DST+1
        jmp rfGap
rfGapAdd:
        clc                     ; DST += gap
        adc DST
        sta DST
        bcc rfColor
        inc DST+1
rfColor:
        lda (SRC),y             ; color
        inc SRC
        bne rfcC
        inc SRC+1
rfcC:
        sta colorTmp
        ldx #$20                ; screen code: 0 -> space, else block
        cmp #1
        bcc rfPut
        ldx #$a0
rfPut:
        txa
        sta (DST),y             ; screen RAM
        lda DST+1
        clc
        adc #COLOROFF
        sta DST+1
        lda colorTmp
        sta (DST),y             ; color RAM (= screen hi + $D4)
        lda DST+1
        sec
        sbc #COLOROFF
        sta DST+1
        inc DST                 ; cursor += 1
        bne rfDec
        inc DST+1
rfDec:
        lda cntLo               ; count -= 1
        sec
        sbc #1
        sta cntLo
        lda cntHi
        sbc #0
        sta cntHi
        ora cntLo
        bne rfGap
rfDone:
        rts

; ---- readSrc: A = next frame byte, SRC += 1 (header reads only) -----------
readSrc:
        ldy #0
        lda (SRC),y
        inc SRC
        bne rsRet
        inc SRC+1
rsRet:
        rts

; ===========================================================================
; Sprite overlay: a burst of eight icons that float up and self-clear.
; ===========================================================================
startBurst:
        sei                     ; arm atomically — the IRQ also reads this state
        sta curId
        clc
        adc #SPRBLOCK0-1
        sta curBlock
        lda curId
        sec
        sbc #1
        asl
        asl
        asl
        sta colBase

        ldx #7
armloop:
        lda #1
        sta sp_active,x
        lda #START_Y
        sta sp_y,x
        lda delayTab,x
        sta sp_delay,x
        lda phaseTab,x
        sta sp_phase,x
        lda curBlock
        sta SPRPTR,x
        txa
        clc
        adc colBase
        tay
        lda sprColorTab,y
        sta VSPRCOL0,x
        dex
        bpl armloop

        lda #0
        sta VSPREN
        sta VSPRMSB
        cli
        rts

stepBurst:
        ldx #7
stbLoop:
        lda sp_active,x
        bne stbAlive
        jmp stbNext
stbAlive:
        lda sp_delay,x
        beq stbMove
        dec sp_delay,x
        jmp stbNext
stbMove:
        inc sp_phase,x
        lda sp_phase,x
        and #$0f
        sta sp_phase,x
        tay
        lda sinTab,y
        sta tmpOff
        and #$80
        beq stbPos
        lda #$ff
stbPos:
        sta tmpOffHi
        clc
        lda baseXLoTab,x
        adc tmpOff
        sta tmpX
        lda baseXHiTab,x
        adc tmpOffHi
        sta tmpXHi

        lda sp_y,x
        sec
        sbc #SPEED
        cmp #TOP_Y
        bcc stbDone
        sta sp_y,x

        txa
        asl
        tay
        lda tmpX
        sta VSPRX0,y
        lda sp_y,x
        sta VSPRX0+1,y

        lda VSPRMSB
        and notBitTab,x
        ldy tmpXHi
        beq stbMsb
        ora bitTab,x
stbMsb:
        sta VSPRMSB
        lda VSPREN
        ora bitTab,x
        sta VSPREN
        jmp stbNext
stbDone:
        lda #0
        sta sp_active,x
        lda VSPREN
        and notBitTab,x
        sta VSPREN
stbNext:
        dex
        bmi stbEnd
        jmp stbLoop
stbEnd:
        rts

; ---- background-player state ----------------------------------------------
curSeq:       .byte 0
frameIdx:     .byte 0
frameCount:   .byte 0
loopCount:    .byte 0
loopsDone:    .byte 0
frDelay:      .byte 0
delayCtr:     .byte 0
lastJiffy:    .byte 0
seqStartLo:   .byte 0
seqStartHi:   .byte 0
fullFlag:     .byte 0
cntLo:        .byte 0
cntHi:        .byte 0
colorTmp:     .byte 0
idleLoopsLeft: .byte 0
rng:          .byte 1
nVar:         .byte 0

; ---- sprite-burst state ---------------------------------------------------
curId:      .byte 0
curBlock:   .byte 0
colBase:    .byte 0
tmpX:       .byte 0
tmpXHi:     .byte 0
tmpOff:     .byte 0
tmpOffHi:   .byte 0
sp_active:  .byte 0,0,0,0,0,0,0,0
sp_y:       .byte 0,0,0,0,0,0,0,0
sp_delay:   .byte 0,0,0,0,0,0,0,0
sp_phase:   .byte 0,0,0,0,0,0,0,0

; ---- sprite tables --------------------------------------------------------
baseXLoTab: .byte 36, 40, 96, 236, 156, 20, 66, 216
baseXHiTab: .byte 0,  1,  0,  0,   0,   1,  0,  0
delayTab:   .byte 0, 24, 6, 30, 12, 42, 18, 36
phaseTab:   .byte 0, 8, 4, 12, 2, 10, 6, 14
sinTab:     .byte 0, 3, 6, 7, 8, 7, 6, 3
            .byte 0, $fd, $fa, $f9, $f8, $f9, $fa, $fd
bitTab:     .byte $01, $02, $04, $08, $10, $20, $40, $80
notBitTab:  .byte $fe, $fd, $fb, $f7, $ef, $df, $bf, $7f
sprColorTab: .byte 2, 2, 2, 2, 2, 2, 2, 2          ; heart (red)
             .byte 1, 1, 1, 1, 1, 1, 1, 1          ; clap (white)
             .byte 1, 7, 8, 2, 3, 5, 14, 4         ; celebrate (rainbow)

; ---- blobs (built by `go run ./gen`) --------------------------------------
framedata:  .incbin "frames.bin"
spriteSrc:  .incbin "sprites.bin"
