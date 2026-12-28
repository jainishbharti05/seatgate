package email

import "crypto/x509"

// Trust lets a test use a mail server with a certificate of its own.
func (s SMTP) Trust(roots *x509.CertPool) SMTP {
	s.roots = roots
	return s
}
