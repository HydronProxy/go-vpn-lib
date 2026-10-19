//go:build tools

package tools

import (
	_ "github.com/ProtonMail/go-srp"

	_ "github.com/ProtonMail/gopenpgp/v2/armor"
	_ "github.com/ProtonMail/gopenpgp/v2/constants"
	_ "github.com/ProtonMail/gopenpgp/v2/crypto"
	_ "github.com/ProtonMail/gopenpgp/v2/helper"
	_ "github.com/ProtonMail/gopenpgp/v2/models"
	_ "github.com/ProtonMail/gopenpgp/v2/subtle"

	_ "golang.org/x/mobile/cmd/gobind"
)
