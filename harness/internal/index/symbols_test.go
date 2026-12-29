package index

import (
	"slices"
	"testing"
)

func TestExtractSymbolsInUnlikeLanguages(t *testing.T) {
	tests := map[string]struct {
		content string
		want    []string
	}{
		"a.go":    {"package a\n\ntype User struct {\n}\n\ntype ID int\n\nfunc (u *User) Name() string {\n\treturn u.first(1)\n}\n\nfunc New[T any](v T) {}\n", []string{"User", "ID", "Name", "New"}},
		"a.py":    {"class User(Base):\n    \"\"\"Class of people.\n\n    Returns the value (or None)\n    \"\"\"\n    async def name(self):\n        return first(1)\n\nrun = lambda x: x\n", []string{"User", "name", "run"}},
		"a.ts":    {"export default class User extends Base {\n  async name(a: string): Promise<string> {\n    if (a) {\n      return first(a)\n    }\n  }\n}\nexport const run = async (a: number) => {\n}\nexport type Id = string\ninterface Shape {\n", []string{"User", "name", "run", "Id", "Shape"}},
		"A.java":  {"public class User extends Base {\n  private static List<String> names(int a) throws IOException {\n    return new Foo(a);\n  }\n  @Override public String toString() {\n    log.info(a);\n", []string{"User", "names", "toString"}},
		"A.cs":    {"namespace App.Core;\npublic sealed record User(string Name);\npublic async Task<int> Run(int a)\n{\n    await Go(a);\n}\n", []string{"App.Core", "User", "Run"}},
		"a.rs":    {"pub(crate) struct User<'a> {\n}\nimpl<T> Shape for User {\n    pub async fn name(&self) -> String {\n", []string{"User", "Shape", "name"}},
		"a.c":     {"static int run(int a, char *b)\n{\n    printf(\"%d\", a);\n    return go(a);\n}\nstruct user {\nchar *name(void) {\n", []string{"run", "user", "name"}},
		"a.rb":    {"module App\n  class User < Base\n    def name?\n      puts first(1)\n    end\n    def self.run(a)\n", []string{"App", "User", "name?", "self.run"}},
		"a.php":   {"<?php\nfinal class User implements Shape {\n  public function name(): string {\n", []string{"User", "name"}},
		"a.ex":    {"defmodule App.User do\n  def name(a), do: a\n  defp run(a) do\n", []string{"App.User", "name", "run"}},
		"a.kt":    {"data class User(val a: Int)\nsuspend fun name(a: Int): String {\nobject Store {\n", []string{"User", "name", "Store"}},
		"a.swift": {"public struct User: Shape {\n  mutating func name(_ a: Int) -> String {\nprotocol Shape {\n", []string{"User", "name", "Shape"}},
		"a.hs":    {"run :: Int -> Int\nrun x = x\n", []string{"run"}},
		"a.sh":    {"run() {\n  echo hi\n}\nfunction stop {\n", []string{"run", "stop"}},
		"a.zig":   {"pub fn run(a: u8) void {\n", []string{"run"}},
		"new.lng": {"def widget(a)\nfunc gadget() {\n", []string{"widget", "gadget"}},
		"doc.md":  {"class User:\n", nil},
		"a.sql":   {"SELECT a FROM b WHERE c IN (1)\n", nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, s := range extractSymbols(name, tt.content) {
				got = append(got, s.Name)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("symbols = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFilesWithoutSymbolsAreListedLast(t *testing.T) {
	dir := writeFiles(t, map[string]string{"a.unknown": "hello\n", "b.py": "def run():\n", "c.bin": "\x00\x01"})
	syms, err := Build(dir, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := FormatSymbols(syms, 0), "b.py:run:1\na.unknown\n"; got != want {
		t.Errorf("map = %q, want %q", got, want)
	}
}
