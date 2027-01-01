package names

import "slices"

// Closest returns up to three of the nearest valid names in a stable order.
func Closest(input string, valid []string) []string {
	valid = slices.Clone(valid)
	slices.Sort(valid)
	valid = slices.Compact(valid)
	var matches []string
	best := -1
	for _, name := range valid {
		distance := editDistance(input, name)
		if best < 0 || distance < best {
			best, matches = distance, matches[:0]
		}
		if distance == best && len(matches) < 3 {
			matches = append(matches, name)
		}
	}
	return matches
}

func editDistance(name, topic string) int {
	input, target := []rune(name), []rune(topic)
	older, previous, current := make([]int, len(target)+1), make([]int, len(target)+1), make([]int, len(target)+1)
	for j := range previous {
		previous[j] = j
	}
	for i, char := range input {
		current[0] = i + 1
		for j, other := range target {
			cost := 0
			if char != other {
				cost = 1
			}
			value := min(previous[j+1]+1, current[j]+1, previous[j]+cost)
			if i > 0 && j > 0 && char == target[j-1] && input[i-1] == other {
				value = min(value, older[j-1]+1)
			}
			current[j+1] = value
		}
		older, previous, current = previous, current, older
	}
	return previous[len(target)]
}
