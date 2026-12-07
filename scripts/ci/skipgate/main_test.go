package main

import (
	"io"
	"slices"
	"strings"
	"testing"
)

func TestRunRejectsUnexpectedSkips(t *testing.T) {
	input := strings.Join([]string{
		`{"Action":"output","Package":"p","Test":"TestDB","Output":"set HUSKY_TEST_DATABASE_URL to run\n"}`,
		`{"Action":"skip","Package":"p","Test":"TestDB"}`,
		`{"Action":"output","Package":"p","Test":"TestLab","Output":"set HUSKY_TEST_GITLAB_LAB_STATE and HUSKY_TEST_DATABASE_URL\n"}`,
		`{"Action":"skip","Package":"p","Test":"TestLab"}`,
		`{"Action":"skip","Package":"p"}`,
	}, "\n")
	got, err := run(strings.NewReader(input), io.Discard)
	if err != nil || !slices.Equal(got, []string{"p TestDB"}) {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestRunRejectsEmptyInput(t *testing.T) {
	if _, err := run(strings.NewReader(""), io.Discard); err == nil {
		t.Fatal("empty input must fail")
	}
}
