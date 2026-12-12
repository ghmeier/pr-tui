package agentplans

import "fmt"

type Doc struct {
	File               string
	Type               string
	Title              string
	Status             string
	Tags               []string
	Created            string
	Author             string
	Updated            string
	Branches           []string
	PullRequestNumbers []int
}

type Row struct {
	Repository string
	Checkout   string
	Path       string
	Doc        Doc
	Statuses   []string
}

func (row Row) Key() string { return row.Repository + "/" + row.Doc.File }

func (row Row) MessagePrefill() string {
	text := fmt.Sprintf("About %s: %s\nFile: .apl/%s\nRepository: %s\n", row.Doc.Type, row.Doc.Title, row.Doc.File, row.Repository)
	if row.Doc.Status != "" {
		text += "Status: " + row.Doc.Status + "\n"
	}
	return text + "\n"
}
