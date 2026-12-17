// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// pawbar-hold keeps a panel's terminal open for pawbar, which draws on it
// from its own process. it tells kitty which tty it holds (katnip reads that
// back), names itself for ps, then sleeps until kitty hangs up on it.
// freestanding: no libc, raw syscalls, so it runs anywhere pawbar does.

#define PR_SET_NAME 15
#define SIG_IGN 1
#define SIGINT 2
#define SIGQUIT 3
#define SIGTSTP 20
#define AT_FDCWD -100

#if defined(__x86_64__)
#define NR_write 1
#define NR_rt_sigaction 13
#define NR_readlinkat 267
#define NR_prctl 157
#define NR_pause 34
#define NR_exit 60
static long sys(long n, long a, long b, long c, long d) {
	long r;
	register long r10 __asm__("r10") = d;
	__asm__ volatile("syscall" : "=a"(r) : "a"(n), "D"(a), "S"(b), "d"(c), "r"(r10) : "rcx", "r11", "memory");
	return r;
}
#elif defined(__aarch64__)
#define NR_write 64
#define NR_rt_sigaction 134
#define NR_readlinkat 78
#define NR_prctl 167
#define NR_ppoll 73
#define NR_exit 93
static long sys(long n, long a, long b, long c, long d) {
	register long x8 __asm__("x8") = n;
	register long x0 __asm__("x0") = a;
	register long x1 __asm__("x1") = b;
	register long x2 __asm__("x2") = c;
	register long x3 __asm__("x3") = d;
	__asm__ volatile("svc 0" : "+r"(x0) : "r"(x8), "r"(x1), "r"(x2), "r"(x3) : "memory");
	return x0;
}
#else
#error "pawbar-hold: add this architecture's syscall stub"
#endif

// the kernel's struct sigaction, same layout on both
struct ksigaction {
	unsigned long handler, flags, restorer, mask;
};

static const char b64[] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

void _start(void) {
	// a stray ^C before katnip puts the tty in raw mode must not end the panel
	struct ksigaction ign = {SIG_IGN, 0, 0, 0};
	sys(NR_rt_sigaction, SIGINT, (long)&ign, 0, 8);
	sys(NR_rt_sigaction, SIGQUIT, (long)&ign, 0, 8);
	sys(NR_rt_sigaction, SIGTSTP, (long)&ign, 0, 8);
	sys(NR_prctl, PR_SET_NAME, (long)"pawbar-hold", 0, 0);

	char tty[64];
	long n = sys(NR_readlinkat, AT_FDCWD, (long)"/proc/self/fd/0", (long)tty, sizeof tty);
	if (n > 0 && n < (long)sizeof tty) {
		// hide the cursor before pawbar can open the tty.
		static const char pre[] = "\033[?25l\033]1337;SetUserVar=katnip_tty=";
		char out[sizeof pre - 1 + 88 + 1];
		long o = 0;
		for (long i = 0; i < (long)sizeof pre - 1; i++)
			out[o++] = pre[i];
		for (long i = 0; i < n; i += 3) {
			unsigned v = (unsigned char)tty[i] << 16;
			if (i + 1 < n) v |= (unsigned char)tty[i + 1] << 8;
			if (i + 2 < n) v |= (unsigned char)tty[i + 2];
			out[o++] = b64[v >> 18 & 63];
			out[o++] = b64[v >> 12 & 63];
			out[o++] = i + 1 < n ? b64[v >> 6 & 63] : '=';
			out[o++] = i + 2 < n ? b64[v & 63] : '=';
		}
		out[o++] = '\007';
		sys(NR_write, 1, (long)out, o, 0);
	}

	for (;;) {
#if defined(__x86_64__)
		sys(NR_pause, 0, 0, 0, 0);
#else
		sys(NR_ppoll, 0, 0, 0, 0);
#endif
	}
}
