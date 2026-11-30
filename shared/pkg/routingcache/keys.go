package routingcache

import "fmt"

const (
	DynamicConfigKey           = "traefik:dynamic_config"
	DynamicConfigGenerationKey = "traefik:dynamic_config:generation"
	DesiredGenerationKey       = "routing:config:desired_generation"
	ObservedGenerationKey      = "routing:config:observed_generation"
	GenerationHeader           = "X-Runara-Routing-Generation"
)

func ProxySubdomainKey(subdomain string) string {
	return fmt.Sprintf("proxy:subdomain:%s", subdomain)
}

func ProjectSubdomainKey(subdomain string) string {
	return fmt.Sprintf("project:subdomain:%s", subdomain)
}
