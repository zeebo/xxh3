package main

import (
	. "github.com/mmcloughlin/avo/build"
	. "github.com/mmcloughlin/avo/operand"
	. "github.com/mmcloughlin/avo/reg"
)

func SSE() {
	ConstraintExpr("!purego,!tinygo")

	// Lay out the prime constant in memory
	primeData := GLOBL("prime_sse", RODATA|NOPTR)
	DATA(0, U32(2654435761))
	DATA(4, U32(2654435761))
	DATA(8, U32(2654435761))
	DATA(12, U32(2654435761))

	{
		TEXT("accumSSE", NOSPLIT, "func(acc *[8]uint64, data, key *byte, len uint64)")
		// %rdi, %rsi, %rdx, %rcx

		acc := Mem{Base: Load(Param("acc"), GP64())}
		data := Mem{Base: Load(Param("data"), GP64())}
		key := Mem{Base: Load(Param("key"), GP64())}
		skey := Mem{Base: Load(Param("key"), GP64())}
		plen := Load(Param("len"), GP64())
		prime := XMM()
		a := [4]VecVirtual{XMM(), XMM(), XMM(), XMM()}
		swap := [4]VecVirtual{XMM(), XMM(), XMM(), XMM()}

		advance := func(n int) {
			ADDQ(U32(n*64), data.Base)
			SUBQ(U32(n*64), plen)
		}

		Label("load")
		{
			MOVOU(acc.Offset(0x00), a[0])
			MOVOU(acc.Offset(0x10), a[1])
			MOVOU(acc.Offset(0x20), a[2])
			MOVOU(acc.Offset(0x30), a[3])
			MOVOU(primeData, prime)
		}

		Label("accum_large")
		{
			CMPQ(plen, U32(1024))
			JLE(LabelRef("accum"))

			for i := 0; i < 16; i++ {
				sse2accum(data, a, swap, 64*i, 8*i, key, i == 0)
			}
			advance(16)
			sse2mergeSwap(a, swap)
			sse2scramble(prime, key, a, 8*16)

			JMP(LabelRef("accum_large"))
		}

		Label("accum")
		for _, s := range swap {
			PXOR(s, s)
		}

		Label("accum_stripe")
		{
			CMPQ(plen, Imm(64))
			JLE(LabelRef("finalize"))

			sse2accum(data, a, swap, 0, 0, skey, false)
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

			sse2accum(data, a, swap, 0, 121, key, false)
		}

		Label("return")
		{
			sse2mergeSwap(a, swap)
			MOVOU(a[0], acc.Offset(0x00))
			MOVOU(a[1], acc.Offset(0x10))
			MOVOU(a[2], acc.Offset(0x20))
			MOVOU(a[3], acc.Offset(0x30))
			RET()
		}
	}

	{
		TEXT("accumBlockSSE", NOSPLIT, "func(acc *[8]uint64, data, key *byte)")

		acc := Mem{Base: Load(Param("acc"), GP64())}
		data := Mem{Base: Load(Param("data"), GP64())}
		key := Mem{Base: Load(Param("key"), GP64())}
		prime := XMM()
		a := [4]VecVirtual{XMM(), XMM(), XMM(), XMM()}
		swap := [4]VecVirtual{XMM(), XMM(), XMM(), XMM()}

		Label("load")
		{
			MOVOU(acc.Offset(0x00), a[0])
			MOVOU(acc.Offset(0x10), a[1])
			MOVOU(acc.Offset(0x20), a[2])
			MOVOU(acc.Offset(0x30), a[3])
			MOVOU(primeData, prime)
		}

		Label("accum_block")
		{
			for i := 0; i < 16; i++ {
				sse2accum(data, a, swap, 64*i, 8*i, key, i == 0)
			}
			sse2mergeSwap(a, swap)
			sse2scramble(prime, key, a, 8*16)
		}

		Label("return")
		{
			MOVOU(a[0], acc.Offset(0x00))
			MOVOU(a[1], acc.Offset(0x10))
			MOVOU(a[2], acc.Offset(0x20))
			MOVOU(a[3], acc.Offset(0x30))
			RET()
		}
	}

	{
		// accumBlocksSSE accumulates and scrambles blocks of 1024 bytes, at least one.
		TEXT("accumBlocksSSE", NOSPLIT, "func(acc *[8]uint64, data, key *byte, blocks uint64)")

		acc := Mem{Base: Load(Param("acc"), GP64())}
		data := Mem{Base: Load(Param("data"), GP64())}
		key := Mem{Base: Load(Param("key"), GP64())}
		blocks := Load(Param("blocks"), GP64())
		prime := XMM()
		a := [4]VecVirtual{XMM(), XMM(), XMM(), XMM()}
		swap := [4]VecVirtual{XMM(), XMM(), XMM(), XMM()}

		MOVOU(acc.Offset(0x00), a[0])
		MOVOU(acc.Offset(0x10), a[1])
		MOVOU(acc.Offset(0x20), a[2])
		MOVOU(acc.Offset(0x30), a[3])
		MOVOU(primeData, prime)

		Label("accum_blocks")
		{
			for i := 0; i < 16; i++ {
				sse2accum(data, a, swap, 64*i, 8*i, key, i == 0)
			}
			ADDQ(U32(1024), data.Base)
			sse2mergeSwap(a, swap)
			sse2scramble(prime, key, a, 8*16)

			DECQ(blocks)
			JNZ(LabelRef("accum_blocks"))
		}

		MOVOU(a[0], acc.Offset(0x00))
		MOVOU(a[1], acc.Offset(0x10))
		MOVOU(a[2], acc.Offset(0x20))
		MOVOU(a[3], acc.Offset(0x30))
		RET()
	}

	Generate()
}

func sse2scramble(prime VecVirtual, key Mem, a [4]VecVirtual, koff int) {
	for n, offset := range []int{0x00, 0x10, 0x20, 0x30} {
		x0, x1 := XMM(), XMM()

		MOVOU(a[n], x0)
		PSRLQ(Imm(0x2f), x0)
		PXOR(x0, a[n])
		MOVOU(key.Offset(koff+offset), x0)
		PXOR(x0, a[n])
		PSHUFD(Imm(0xf5), a[n], x1) // 3 3 1 1
		PMULULQ(prime, a[n])
		PMULULQ(prime, x1)
		PSLLQ(Imm(0x20), x1)

		PADDQ(x1, a[n])
	}
}

// sse2mergeSwap adds the data sums, with the two words of each lane pair swapped, to a.
func sse2mergeSwap(a, swap [4]VecVirtual) {
	for n := range a {
		PSHUFD(Imm(78), swap[n], swap[n])
		PADDQ(swap[n], a[n])
	}
}

// sse2accum adds the products of one stripe to a and its data, not swapped, to swap.
func sse2accum(data Mem, a, swap [4]VecVirtual, doff, koff int, key Mem, first bool) {
	for n, offset := range []int{0x00, 0x10, 0x20, 0x30} {
		x0, x1 := XMM(), XMM()

		MOVOU(data.Offset(doff+offset), x0)
		MOVOU(key.Offset(koff+offset), x1)
		PXOR(x0, x1)
		if first {
			MOVOU(x0, swap[n])
		} else {
			PADDQ(x0, swap[n])
		}
		PSHUFD(Imm(49), x1, x0)
		PMULULQ(x1, x0)
		PADDQ(x0, a[n])
	}
}
