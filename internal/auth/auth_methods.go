package auth

// AuthMethodSet is a set of permitted HTTP authentication methods. An empty
// set permits every method.
type AuthMethodSet []AuthMethod

// Allows reports whether method is in the set. An empty set permits every
// method.
func (s AuthMethodSet) Allows(method AuthMethod) bool {
	if len(s) == 0 {
		return true
	}
	for _, allowed := range s {
		if allowed == method {
			return true
		}
	}
	return false
}
