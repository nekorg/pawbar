// Copyright (c) 2025 Nekorg All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.
//
// SPDX-License-Identifier: bsd

// pawbar-hold for FreeBSD. same job as hold.c, but with a libc, because the
// syscall numbers there are not something a program should rely on.

#include <signal.h>
#include <stdio.h>
#include <string.h>
#include <sys/types.h>
#include <unistd.h>

static const char b64[] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

int main(void) {
	signal(SIGINT, SIG_IGN);
	signal(SIGQUIT, SIG_IGN);
	signal(SIGTSTP, SIG_IGN);

	const char *tty = ttyname(STDIN_FILENO);
	if (tty) {
		size_t n = strlen(tty);
		// hide the cursor before pawbar can open the tty.
		fputs("\033[?25l\033]1337;SetUserVar=katnip_tty=", stdout);
		for (size_t i = 0; i < n; i += 3) {
			unsigned v = (unsigned char)tty[i] << 16;
			if (i + 1 < n) v |= (unsigned char)tty[i + 1] << 8;
			if (i + 2 < n) v |= (unsigned char)tty[i + 2];
			putchar(b64[v >> 18 & 63]);
			putchar(b64[v >> 12 & 63]);
			putchar(i + 1 < n ? b64[v >> 6 & 63] : '=');
			putchar(i + 2 < n ? b64[v & 63] : '=');
		}
		putchar('\007');
		fflush(stdout);
	}

	for (;;)
		pause();
}
