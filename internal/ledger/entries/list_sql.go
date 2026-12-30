package entries

// SpentSide says on which side a category line s is, c being its category (grand-livre.md). A category
// of one sense keeps its lines on its side; for "both" and no category the sign decides, and refund
// reverses it.
const SpentSide = "CASE c.sense WHEN 'expense' THEN true WHEN 'income' THEN false ELSE (s.amount < 0) <> s.refund END"
