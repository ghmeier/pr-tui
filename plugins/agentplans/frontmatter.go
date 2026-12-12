package agentplans

import "strings"

const frontMatterFence = "---"

func withoutFrontMatter(body string) string {
	lines := strings.Split(body, "\n")
	if strings.TrimRight(lines[0], " \r") != frontMatterFence {
		return body
	}
	for index := 1; index < len(lines); index++ {
		if strings.TrimRight(lines[index], " \r") == frontMatterFence {
			return strings.Join(lines[index+1:], "\n")
		}
	}
	return body
}
