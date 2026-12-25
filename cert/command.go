package cert

import (
	"errors"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"reqtap/config"
)

func RunCommand(args []string, output io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: ReqTap.exe cert <list|revoke <serial-hex>|rotate>")
	}

	switch args[0] {
	case "rotate":
		if len(args) != 1 {
			return errors.New("usage: ReqTap.exe cert rotate")
		}
		ca, err := RotateCA()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(output, "CA rotated. New CA: %s\nCRL URL: %s\nStart ReqTap, then run verify.ps1 to replace old trusted ReqTap certificates.\n", ca.CertPath(), config.Get().CRLURL)
		return err

	case "list":
		if len(args) != 1 {
			return errors.New("usage: ReqTap.exe cert list")
		}
		ca, err := NewCA()
		if err != nil {
			return err
		}
		records := ca.Certificates()
		if len(records) == 0 {
			_, err := fmt.Fprintln(output, "No issued certificates.")
			return err
		}
		writer := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
		fmt.Fprintln(writer, "SERIAL (HEX)\tHOST\tEXPIRES\tSTATUS")
		for _, record := range records {
			status := "active"
			if record.RevokedAt != nil {
				status = "revoked"
			} else if time.Now().After(record.ExpiresAt) {
				status = "expired"
			}
			fmt.Fprintf(writer, "%s\t%s\t%s\t%s\n", record.Serial, record.Host, record.ExpiresAt.Format(time.RFC3339), status)
		}
		return writer.Flush()

	case "revoke":
		if len(args) != 2 {
			return errors.New("usage: ReqTap.exe cert revoke <serial-hex>")
		}
		ca, err := NewCA()
		if err != nil {
			return err
		}
		if err := ca.RevokeCertificate(args[1]); err != nil {
			return err
		}
		_, err = fmt.Fprintf(output, "Revoked certificate serial %s.\n", args[1])
		return err

	default:
		return errors.New("usage: ReqTap.exe cert <list|revoke <serial-hex>|rotate>")
	}
}
