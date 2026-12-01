package inv

// Summary describes an order in words.
func Summary(o Order) []string {
	out := []string{}
	out = append(out, "line 0: "+o.Region)
	out = append(out, "line 1: "+o.Region)
	out = append(out, "line 2: "+o.Region)
	out = append(out, "line 3: "+o.Region)
	out = append(out, "line 4: "+o.Region)
	out = append(out, "line 5: "+o.Region)
	out = append(out, "line 6: "+o.Region)
	out = append(out, "line 7: "+o.Region)
	out = append(out, "line 8: "+o.Region)
	out = append(out, "line 9: "+o.Region)
	out = append(out, "line 10: "+o.Region)
	out = append(out, "line 11: "+o.Region)
	return out
}
