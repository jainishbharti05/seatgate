package booking

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"strings"
	"time"
	_ "time/tzdata" // the time zones, because the container has none
	"uuid"

	"github.com/jainishbharti05/seatgate/api/internal/email"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
)

// confirmationLifetime is how long the worker tries to send the email. The
// tickets are also on the website, so nothing is lost after that.
const confirmationLifetime = 3 * 24 * time.Hour

// tmdbCredit is the sentence that TMDB asks for wherever its data is shown.
const tmdbCredit = "This product uses the TMDB API but is not endorsed or certified by TMDB."

// Confirmation writes the email that someone gets with their tickets.
type Confirmation struct {
	codes     ticket.Codes
	publicURL string
}

func NewConfirmation(codes ticket.Codes, publicURL string) *Confirmation {
	return &Confirmation{codes, publicURL}
}

// Queue stores the email for a booking that was just confirmed. Give it the
// transaction that confirms it.
func (c *Confirmation) Queue(ctx context.Context, q *store.Queries, bookingID uuid.UUID) error {
	buyer, err := q.BookingBuyer(ctx, bookingID)
	if err != nil {
		return fmt.Errorf("find buyer: %w", err)
	}
	b, err := get(ctx, q, c.codes, buyer.ID, bookingID)
	if err != nil {
		return err
	}
	m, err := c.write(b)
	if err != nil {
		return fmt.Errorf("write confirmation: %w", err)
	}
	m.To = buyer.Email
	return email.Queue(ctx, q, m, confirmationLifetime)
}

//go:embed confirmation_email.html
var confirmationHTML string

var confirmationTemplate = template.Must(template.New("confirmation").Parse(confirmationHTML))

// paper has the colours of tickets in light and dark mode, as in styles.css.
var paper = map[string][2]string{
	"concert": {"#f7c3d0", "#6b2f44"},
	"comedy":  {"#f8dd72", "#5e4a0d"},
	"theatre": {"#c5d9f3", "#274769"},
	"sport":   {"#f5b993", "#6d3c1d"},
	"movie":   {"#d5c9ee", "#473b72"},
}

type emailTicket struct {
	Section, Place, Code string
	Picture              template.URL
}

func (c *Confirmation) write(b Booking) (email.Message, error) {
	zone, err := time.LoadLocation(b.Event.TimeZone)
	if err != nil {
		return email.Message{}, err
	}
	m := email.Message{Subject: "Your tickets for " + b.Event.Name}
	var tickets []emailTicket
	for i, s := range b.Seats {
		if s.Ticket == nil {
			return email.Message{}, fmt.Errorf("seat %d has no ticket", s.ID)
		}
		qr, err := ticket.NewQR(s.Ticket.Code)
		if err != nil {
			return email.Message{}, err
		}
		picture := email.Image{Name: fmt.Sprintf("ticket-%d", i+1), PNG: qr.PNG()}
		m.Images = append(m.Images, picture)
		tickets = append(tickets, emailTicket{
			Section: s.Section, Place: fmt.Sprintf("Row %s, seat %d", s.Row, s.Number),
			Code: ticket.Spaced(s.Ticket.Code), Picture: picture.Source(),
		})
	}
	where := b.Event.Venue + ", " + b.Event.City
	when := b.Event.StartsAt.In(zone).Format("Monday 2 January 2006, 3:04 PM")
	total := fmt.Sprintf("$%d.%02d", b.TotalCents/100, b.TotalCents%100)
	link := c.publicURL + "/orders/" + b.ID.String()
	credit := ""
	if b.Event.TMDBID != nil {
		credit = tmdbCredit
	}

	var html bytes.Buffer
	err = confirmationTemplate.Execute(&html, map[string]any{
		"Name": b.Event.Name, "Where": where, "When": when, "Tickets": tickets, "Total": total, "Link": link, "Credit": credit,
		"Paper": template.CSS(paper[b.Event.Category][0]), "DarkPaper": template.CSS(paper[b.Event.Category][1]),
	})
	if err != nil {
		return email.Message{}, err
	}
	m.HTML = html.String()

	var text strings.Builder
	fmt.Fprintf(&text, "Your tickets for %s\n\n%s\n%s, local time\n\n", b.Event.Name, where, when)
	text.WriteString("Each ticket lets one person in, once. Show its QR code at the entrance, or read out its code.\n\n")
	for _, t := range tickets {
		fmt.Fprintf(&text, "%s, %s\nCode: %s\n\n", t.Section, t.Place, t.Code)
	}
	fmt.Fprintf(&text, "Paid: %s\nYour tickets online: %s\n", total, link)
	if credit != "" {
		fmt.Fprintf(&text, "\n%s\n", credit)
	}
	m.Text = text.String()
	return m, nil
}
