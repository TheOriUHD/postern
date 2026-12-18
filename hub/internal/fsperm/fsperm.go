// Package fsperm checks and sets "only the Hub can read this" for the data
// folder, the database and the master key. On Unix that is the mode bits;
// on Windows, where Go reports every file as 0666, it is the file's DACL.
package fsperm
