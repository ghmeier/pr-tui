package plugin

import "slices"

// arrange sets the rows to show from the rows as loaded: by section first, then with the rows of
// each group moved together. Every path that changes the rows or the column values goes through
// it, so the same data always gives the same order.
func (board *boardState) arrange() {
	groupColumns := board.groupColumns()
	if board.spec.Section == nil && len(groupColumns) == 0 {
		board.rows = board.loaded
		return
	}
	order := make([]int, len(board.loaded))
	for index := range order {
		order[index] = index
	}
	sections := make([]int, len(board.loaded))
	if board.spec.Section != nil {
		for index, row := range board.loaded {
			sections[index] = board.spec.Section(row)
		}
		slices.SortStableFunc(order, func(first, second int) int { return sections[first] - sections[second] })
	}
	for _, column := range groupColumns {
		order = board.clusterByGroup(order, sections, column)
	}
	board.rows = make([]Row, len(order))
	for position, index := range order {
		board.rows[position] = board.loaded[index]
	}
}

// groupColumns are the board's columns that cluster rows, in column order.
func (board *boardState) groupColumns() []int {
	var columns []int
	for index, column := range board.spec.Columns {
		if column.Group != nil {
			columns = append(columns, index)
		}
	}
	return columns
}

// clusterByGroup moves each row that shares a group value with an earlier row of the same
// section up to just after the last row already placed for that group, keeping their order. A row
// never leaves its section, because the group is only looked for within it.
func (board *boardState) clusterByGroup(order, sections []int, column int) []int {
	type sectionGroup struct {
		section int
		group   string
	}
	members := map[sectionGroup][]int{}
	groupOf := make([]string, len(board.loaded))
	for _, index := range order {
		row := board.loaded[index]
		groupOf[index] = board.spec.Columns[column].Group(row, board.data[column][row.Key()])
		if groupOf[index] != "" {
			key := sectionGroup{sections[index], groupOf[index]}
			members[key] = append(members[key], index)
		}
	}
	placed := make([]bool, len(board.loaded))
	clustered := make([]int, 0, len(order))
	for _, index := range order {
		if placed[index] {
			continue
		}
		if groupOf[index] == "" {
			clustered = append(clustered, index)
			continue
		}
		for _, member := range members[sectionGroup{sections[index], groupOf[index]}] {
			placed[member] = true
			clustered = append(clustered, member)
		}
	}
	return clustered
}
