package sitterutil

// IsComment reports whether a node kind is a comment. Go, TypeScript and C#
// name every comment "comment"; Rust and Kotlin name them "line_comment" and
// "block_comment".
func IsComment(kind string) bool {
	return kind == "comment" || kind == "line_comment" || kind == "block_comment"
}

// CommentKinds lists the kinds IsComment accepts, for walks that take a list.
var CommentKinds = []string{"comment", "line_comment", "block_comment"}
