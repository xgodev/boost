package saml

import (
	"github.com/xgodev/boost/factory/contrib/labstack/echo/v4"
	"github.com/xgodev/boost/wrapper/config"
)

const (
	root           = echo.PluginsRoot + ".saml"
	enabled        = ".enabled"
	idpMetadataURL = ".idpMetadataUrl"
	entityID       = ".entityId"
	rootURL        = ".rootUrl"
	certificate    = ".certificate"
	key            = ".key"
	emailAttribute = ".emailAttribute"
	allowedDomains = ".allowedDomains"
)

func init() {
	ConfigAdd(root)
}

// ConfigAdd registers the saml plugin keys under path.
func ConfigAdd(path string) {
	config.Add(path+enabled, false, "enable/disable browser login with a SAML identity provider")
	config.Add(path+idpMetadataURL, "", "url of the identity provider's metadata, read on the first login")
	config.Add(path+entityID, "", "entity id of this service provider; empty uses <rootUrl>/auth/saml/metadata")
	config.Add(path+rootURL, "", "public url of this server, e.g. https://svc.example.com: the ACS is <rootUrl>/auth/saml/acs")
	config.Add(path+certificate, "", "PEM certificate of this service provider, published in its metadata; optional, with key")
	config.Add(path+key, "", "PEM private key of the certificate, to sign requests and read encrypted assertions; optional, with certificate")
	config.Add(path+emailAttribute, "", "assertion attribute (Name or FriendlyName) holding the email; empty reads the NameID")
	config.Add(path+allowedDomains, []string{}, "email domains allowed to log in; empty allows any")
}
