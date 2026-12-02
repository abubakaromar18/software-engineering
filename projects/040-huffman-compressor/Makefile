# huff — static canonical-Huffman compressor.
#
#   make            build the library and the `huff` CLI into build/
#   make test       unit tests + CLI end-to-end tests
#   make sanitize   the same under AddressSanitizer + UBSan
#   make valgrind   unit tests under valgrind (leaks are errors)
#   make clean

CC      ?= cc
CFLAGS  ?= -O2 -g
WARN    := -std=c11 -Wall -Wextra -Wpedantic -Wshadow -Wstrict-prototypes \
           -Wmissing-prototypes -Wconversion -Wno-sign-conversion -Werror
BUILD   ?= build

LIB_SRC := src/bitio.c src/heap.c src/crc32.c src/codebook.c src/huff.c
LIB_OBJ := $(LIB_SRC:src/%.c=$(BUILD)/obj/%.o)
HEADERS := $(wildcard include/*.h src/*.h)
LIB     := $(BUILD)/libhuff.a
BIN     := $(BUILD)/huff

TEST_SRC := $(wildcard tests/*.c)
TESTS    := $(BUILD)/unit_tests

.PHONY: all test sanitize valgrind clean
all: $(BIN) $(TESTS)

$(BUILD)/obj/%.o: src/%.c $(HEADERS)
	@mkdir -p $(@D)
	$(CC) $(WARN) $(CFLAGS) -Iinclude -c $< -o $@

$(LIB): $(LIB_OBJ)
	$(AR) rcs $@ $^

$(BIN): src/main.c $(LIB) include/huff.h
	$(CC) $(WARN) $(CFLAGS) -Iinclude $< $(LIB) -o $@

# Tests reach into internal headers (src/) to unit-test each module.
$(TESTS): $(TEST_SRC) tests/test.h $(LIB) $(HEADERS)
	$(CC) $(WARN) $(CFLAGS) -Iinclude -Isrc $(TEST_SRC) $(LIB) -o $@

test: all
	./$(TESTS)
	tests/cli_test.sh ./$(BIN)

sanitize:
	ASAN_OPTIONS=detect_leaks=1 UBSAN_OPTIONS=halt_on_error=1:print_stacktrace=1 \
	    $(MAKE) BUILD=build/san \
	    CFLAGS="-O1 -g -fsanitize=address,undefined -fno-omit-frame-pointer" test

valgrind: $(TESTS)
	valgrind --quiet --error-exitcode=99 --leak-check=full \
	    --errors-for-leak-kinds=all ./$(TESTS)

clean:
	rm -rf build
