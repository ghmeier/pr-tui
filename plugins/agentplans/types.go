package agentplans

import "fmt"

// Doc is one apl document.
type Doc struct {
	// File is relative to the checkout's .apl directory.
	File  string
	Type  string
	Title string
	// Status is empty when the document has none.
	Status  string
	Tags    []string
	Created string
	// Author is the account name, or else the git name, of whoever first added the document to the
	// docs branch, or empty when unknown.
	Author string
	// Updated is the date as apl prints it, YYYY-MM-DD.
	Updated string
	// Branches are the branches the document was linked to with apl link.
	Branches []string
	// PullRequestNumbers are the pull requests the document's text mentions, each once, largest
	// first.
	PullRequestNumbers []int
}

// Row is a row of the board.
type Row struct {
	// Repository is the base name of the checkout.
	Repository string
	// Checkout is the absolute path of the local clone that holds the document.
	Checkout string
	// Path is the absolute path of the document's file.
	Path string
	Doc  Doc
	// Statuses are the statuses that apl allows for the document's type in its checkout, or
	// none when apl does not list the type.
	Statuses []string
}

// Key is the repository and file, which stay the same across refreshes.
func (row Row) Key() string { return row.Repository + "/" + row.Doc.File }

// MessagePrefill is what a message about the document starts with: enough to tell the receiver
// exactly which document the text is about, and an empty line to write on.
func (row Row) MessagePrefill() string {
	text := fmt.Sprintf("About %s: %s\nFile: .apl/%s\nRepository: %s\n", row.Doc.Type, row.Doc.Title, row.Doc.File, row.Repository)
	if row.Doc.Status != "" {
		text += "Status: " + row.Doc.Status + "\n"
	}
	return text + "\n"
}
