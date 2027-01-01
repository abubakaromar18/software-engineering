# sbt is the primary build (see build.sbt). The offline-* targets build with
# plain scalac/java against a directory of pre-fetched jars, for machines where
# sbt cannot reach Maven Central. LIB_DIR must contain
# scala-parallel-collections_3, munit_3, junit (+ hamcrest) and test-interface.

SBT       ?= sbt
SCALAC    ?= scalac
SCALA_LIB ?= $(dir $(shell command -v $(SCALAC)))../lib
LIB_DIR   ?= lib
OUT       := target/offline
CP_MAIN   := $(shell ls $(LIB_DIR)/*.jar 2>/dev/null | grep parallel-collections | tr '\n' ':')
CP_ALL    := $(shell ls $(LIB_DIR)/*.jar 2>/dev/null | tr '\n' ':')
RUNTIME   := $(SCALA_LIB)/scala-library-2.13.14.jar:$(SCALA_LIB)/scala3-library_3-3.3.4.jar
ARGS      ?= help

.PHONY: build test run bench clean offline-build offline-test offline-run

build:
	$(SBT) compile

test:
	$(SBT) test

run:
	$(SBT) "run $(ARGS)"

bench:
	$(SBT) "run bench"

offline-build:
	mkdir -p $(OUT)/main $(OUT)/test
	$(SCALAC) -deprecation -feature -Wunused:all -classpath "$(CP_MAIN)" -d $(OUT)/main $$(find src/main/scala -name '*.scala')
	cp -r src/main/resources/. $(OUT)/main/
	$(SCALAC) -deprecation -feature -classpath "$(OUT)/main:$(CP_ALL)" -d $(OUT)/test $$(find src/test/scala -name '*.scala')

offline-test: offline-build
	java -cp "$(OUT)/main:$(OUT)/test:$(CP_ALL)$(RUNTIME)" org.junit.runner.JUnitCore \
	  $$(cd $(OUT)/test && find . -name '*Suite.class' | sed 's|^\./||; s|\.class$$||; s|/|.|g' | sort)

offline-run: offline-build
	java -cp "$(OUT)/main:$(CP_MAIN)$(RUNTIME)" mapreduce.cli.Main $(ARGS)

clean:
	rm -rf target project/target project/project
