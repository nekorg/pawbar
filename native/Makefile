HOLD := ../internal/hold/pawbar-hold
# freestanding, so a cross build needs a compiler and no libc, e.g. for arm64:
#   make HOLD_CC="clang --target=aarch64-linux-gnu -fuse-ld=lld" HOLD_OBJCOPY=llvm-objcopy
HOLD_CC ?= $(CC)
HOLD_OBJCOPY ?= objcopy
HOLD_CFLAGS ?= -Os -ffreestanding -fno-builtin -fno-asynchronous-unwind-tables -fno-unwind-tables \
	-fno-stack-protector -fno-ident -fcf-protection=none -fno-pie -no-pie -static -nostdlib \
	-Wl,--build-id=none -Wl,-z,norelro -Wl,-z,noseparate-code -Wl,--no-eh-frame-hdr -Wl,-n -s

.PHONY: all resvg clean
all: resvg $(HOLD)

resvg:
	cargo build --release --manifest-path resvg/Cargo.toml

ifeq ($(shell uname -s),FreeBSD)
$(HOLD): hold/hold_freebsd.c
	$(HOLD_CC) -Os -s -Wall -Wextra -o $@ $<
else
$(HOLD): hold/hold.c
	$(HOLD_CC) $(HOLD_CFLAGS) -Wall -Wextra -o $@ $<
	$(HOLD_OBJCOPY) -R .comment -R .note.GNU-stack $@
endif

clean:
	rm -f $(HOLD)
	cargo clean --manifest-path resvg/Cargo.toml
