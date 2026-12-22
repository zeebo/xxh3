package main

import (
	. "github.com/mmcloughlin/avo/build"
	. "github.com/mmcloughlin/avo/operand"
	. "github.com/mmcloughlin/avo/reg"
)

func AVX() {
	ConstraintExpr("!purego,!tinygo")

	// Lay out the prime constant in memory, copy it so no unpack is needed.
	primeData := GLOBL("prime_avx", RODATA|NOPTR)
	for i := 0; i < 32; i += 8 {
		DATA(i, U64(2654435761))
	}

	{
		// loadEarly will fill up remaining registers with key values.
		// This can reduce L1 fetch pressure.
		const loadEarly = true

		TEXT("accumAVX2", NOSPLIT, "func(acc *[8]uint64, data, key *byte, len uint64)")
		// %rdi, %rsi, %rdx, %rcx

		acc := Mem{Base: Load(Param("acc"), GP64())}
		data := Mem{Base: Load(Param("data"), GP64())}
		key := Mem{Base: Load(Param("key"), GP64())}
		skey := Mem{Base: Load(Param("key"), GP64())}
		plen := Load(Param("len"), GP64())
		prime := YMM()

		// a[0] contains merged values
		// a[1] is the block sum used for the accum_large loop. It starts fresh each block,
		// so the chain carried between blocks is one add plus the scramble.
		// a[2] is the sum of the data words. It is swapped once, when it is added to a[0].
		a := [3][2]VecVirtual{{YMM(), YMM()}, {YMM(), YMM()}, {YMM(), YMM()}}

		advance := func(n int) {
			ADDQ(U32(n*64), data.Base)
			SUBQ(U32(n*64), plen)
		}

		// Preload a number of keys to fill regs, and interleave them.
		var loadedOffset = make(map[int]Op)

		Label("load")
		{
			// The caller has just written acc with 16-byte stores. Read it back in 16-byte
			// pieces so store-to-load forwarding does not fail on a load spanning several.
			VMOVDQU(acc.Offset(0x00), a[0][0].AsX())
			VINSERTI128(Imm(1), acc.Offset(0x10), a[0][0], a[0][0])
			VMOVDQU(acc.Offset(0x20), a[0][1].AsX())
			VINSERTI128(Imm(1), acc.Offset(0x30), a[0][1], a[0][1])
			VMOVDQU(primeData, prime)

			CMPQ(plen, U32(1024))
			JLE(LabelRef("accum"))

			used := 0
			for i := 0; i < 16; i++ {
				offset := i * 8
				nextOffset := i*8 + 32
				if loadEarly && used < 5 {
					loadedOffset[nextOffset] = YMM()
					VMOVDQU(key.Offset(nextOffset), loadedOffset[nextOffset])
					used++
				} else if loadedOffset[nextOffset] == nil {
					loadedOffset[nextOffset] = key.Offset(nextOffset)
				}
				if loadedOffset[offset] == nil {
					loadedOffset[offset] = key.Offset(offset)
				}
			}
		}

		Label("accum_large")
		{
			for i := 0; i < 16; i++ {
				avx2accumLoaded(data, a, 64*i, loadedOffset[i*8], loadedOffset[i*8+32], true, i == 0)
			}
			avx2mergeSums(a)
			advance(16)

			avx2scramble(prime, key, a[0], 8*16)

			CMPQ(plen, U32(1024))
			JLE(LabelRef("accum"))
			JMP(LabelRef("accum_large"))
		}

		Label("accum")
		VPXOR(a[2][0], a[2][0], a[2][0])
		VPXOR(a[2][1], a[2][1], a[2][1])

		Label("accum_stripe")
		{
			CMPQ(plen, Imm(64))
			JLE(LabelRef("finalize"))

			avx2accum(data, a, 0, 0, skey)
			advance(1)
			ADDQ(U32(8), skey.Base)

			JMP(LabelRef("accum_stripe"))
		}

		Label("finalize")
		{
			CMPQ(plen, Imm(0))
			JE(LabelRef("return"))

			SUBQ(Imm(64), data.Base)
			ADDQ(plen, data.Base)

			avx2accum(data, a, 0, 121, key)
		}

		Label("return")
		{
			for n := range a[0] {
				VPSHUFD(Imm(78), a[2][n], a[2][n])
				VPADDQ(a[0][n], a[2][n], a[0][n])
			}
			VMOVDQU(a[0][0], acc.Offset(0x00))
			VMOVDQU(a[0][1], acc.Offset(0x20))
			VZEROUPPER()
			RET()
		}
	}

	{
		TEXT("accumBlockAVX2", NOSPLIT, "func(acc *[8]uint64, data, key *byte)")

		acc := Mem{Base: Load(Param("acc"), GP64())}
		data := Mem{Base: Load(Param("data"), GP64())}
		key := Mem{Base: Load(Param("key"), GP64())}
		prime := YMM()
		a := [3][2]VecVirtual{{YMM(), YMM()}, {YMM(), YMM()}, {YMM(), YMM()}}

		// Preload a number of keys to fill regs, and interleave them.
		var loadedOffset = make(map[int]Op)

		Label("load")
		{
			const loadEarly = false
			VMOVDQU(acc.Offset(0x00), a[0][0])
			VMOVDQU(acc.Offset(0x20), a[0][1])
			VMOVDQU(primeData, prime)

			used := 0
			for i := 0; i < 16; i++ {
				offset := i * 8
				nextOffset := i*8 + 32
				if loadEarly && used < 5 {
					loadedOffset[nextOffset] = YMM()
					VMOVDQU(key.Offset(nextOffset), loadedOffset[nextOffset])
					used++
				} else if loadedOffset[nextOffset] == nil {
					loadedOffset[nextOffset] = key.Offset(nextOffset)
				}
				if loadedOffset[offset] == nil {
					loadedOffset[offset] = key.Offset(offset)
				}
			}
		}

		Label("accum_block")
		{
			for i := 0; i < 16; i++ {
				avx2accumLoaded(data, a, 64*i, loadedOffset[i*8], loadedOffset[i*8+32], false, i == 0)
			}
			avx2mergeSums(a)
			avx2scramble(prime, key, a[0], 8*16)
		}

		Label("return")
		{
			VMOVDQU(a[0][0], acc.Offset(0x00))
			VMOVDQU(a[0][1], acc.Offset(0x20))
			VZEROUPPER()
			RET()
		}
	}

	{
		// accumBlocksAVX2 accumulates and scrambles blocks of 1024 bytes, at least one.
		TEXT("accumBlocksAVX2", NOSPLIT, "func(acc *[8]uint64, data, key *byte, blocks uint64)")

		acc := Mem{Base: Load(Param("acc"), GP64())}
		data := Mem{Base: Load(Param("data"), GP64())}
		key := Mem{Base: Load(Param("key"), GP64())}
		blocks := Load(Param("blocks"), GP64())
		prime := YMM()
		a := [3][2]VecVirtual{{YMM(), YMM()}, {YMM(), YMM()}, {YMM(), YMM()}}

		// Preload keys as accumAVX2 does.
		var loadedOffset = make(map[int]Op)
		VMOVDQU(acc.Offset(0x00), a[0][0])
		VMOVDQU(acc.Offset(0x20), a[0][1])
		VMOVDQU(primeData, prime)
		used := 0
		for i := 0; i < 16; i++ {
			offset := i * 8
			nextOffset := i*8 + 32
			if used < 5 {
				loadedOffset[nextOffset] = YMM()
				VMOVDQU(key.Offset(nextOffset), loadedOffset[nextOffset])
				used++
			} else if loadedOffset[nextOffset] == nil {
				loadedOffset[nextOffset] = key.Offset(nextOffset)
			}
			if loadedOffset[offset] == nil {
				loadedOffset[offset] = key.Offset(offset)
			}
		}

		Label("accum_blocks")
		{
			for i := 0; i < 16; i++ {
				avx2accumLoaded(data, a, 64*i, loadedOffset[i*8], loadedOffset[i*8+32], true, i == 0)
			}
			avx2mergeSums(a)
			ADDQ(U32(1024), data.Base)
			avx2scramble(prime, key, a[0], 8*16)

			DECQ(blocks)
			JNZ(LabelRef("accum_blocks"))
		}

		VMOVDQU(a[0][0], acc.Offset(0x00))
		VMOVDQU(a[0][1], acc.Offset(0x20))
		VZEROUPPER()
		RET()
	}

	Generate()
}

func avx2scramble(prime VecVirtual, key Mem, a [2]VecVirtual, koff int) {
	for n, offset := range []int{0x00, 0x20} {
		y0, y1 := YMM(), YMM()

		VPSRLQ(Imm(0x2f), a[n], y0)
		VPXOR(a[n], y0, y0)
		VPXOR(key.Offset(koff+offset), y0, y0)
		VPMULUDQ(prime, y0, y1)
		VPSHUFD(Imm(0xf5), y0, y0)
		VPMULUDQ(prime, y0, y0)
		VPSLLQ(Imm(0x20), y0, y0)

		VPADDQ(y1, y0, a[n])
	}
}

// avx2mergeSums adds the product sum a[1] and the swapped data sum a[2] of one block to a[0].
func avx2mergeSums(a [3][2]VecVirtual) {
	for n := range a[0] {
		VPSHUFD(Imm(78), a[2][n], a[2][n])
		VPADDQ(a[1][n], a[2][n], a[1][n])
		VPADDQ(a[0][n], a[1][n], a[0][n])
	}
}

// avx2accum adds the products of one stripe to a[0] and its data, not swapped, to a[2].
func avx2accum(data Mem, a [3][2]VecVirtual, doff, koff int, key Mem) {
	for n, offset := range []int{0x00, 0x20} {
		y0, y1 := YMM(), YMM()
		VMOVDQU(data.Offset(doff+offset), y0)
		VPXOR(key.Offset(koff+offset), y0, y1)
		VPADDQ(a[2][n], y0, a[2][n])
		VPSHUFD(Imm(49), y1, y0)
		VPMULUDQ(y1, y0, y1)
		VPADDQ(a[0][n], y1, a[0][n])
	}
}

// avx2accumLoaded adds the products of one stripe to a[1] and its data, not swapped, to a[2].
func avx2accumLoaded(data Mem, a [3][2]VecVirtual, doff int, k0, k1 Op, prefetch, first bool) {
	if prefetch {
		// Prefetch once per cacheline (64 bytes), one block ahead.
		PREFETCHT0(data.Offset(doff + 1024))
	}
	for n, k := range []Op{k0, k1} {
		y0, y1 := YMM(), YMM()
		if first {
			VMOVDQU(data.Offset(doff+n*0x20), a[2][n])
			VPXOR(k, a[2][n], y1)
			VPSHUFD(Imm(49), y1, y0)
			VPMULUDQ(y1, y0, a[1][n])
			continue
		}
		VMOVDQU(data.Offset(doff+n*0x20), y0)
		VPXOR(k, y0, y1)
		VPADDQ(a[2][n], y0, a[2][n])
		VPSHUFD(Imm(49), y1, y0)
		VPMULUDQ(y1, y0, y1)
		VPADDQ(a[1][n], y1, a[1][n])
	}
}
