// Copyright (c) David Bond, Tailscale Inc, & Contributors
// SPDX-License-Identifier: MIT

package tailscale

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/echoprovider"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"tailscale.com/client/tailscale/v2"
)

// testEphemeralTailnetKey opens an ephemeral key and hands it to the echo
// provider, which is the only way to observe an ephemeral value from a test:
// `echo.test.data` mirrors whatever the ephemeral resource returned.
const testEphemeralTailnetKey = `
	ephemeral "tailscale_tailnet_key" "example_key" {
		reusable = false
		ephemeral = true
		preauthorized = true
		tags = ["tag:server"]
		expiry = 3600
		description = "Example key"
	}

	provider "echo" {
		data = ephemeral.tailscale_tailnet_key.example_key
	}

	resource "echo" "test" {}
`

func testEchoProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"echo": echoprovider.NewProviderServer(),
	}
}

func TestProvider_TailscaleTailnetKeyEphemeral(t *testing.T) {
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_10_0),
		},
		PreCheck: func() {
			testServer.ResponseCode = http.StatusOK
			testServer.ResponseBody = tailscale.Key{
				ID:            "test",
				KeyType:       "auth",
				Key:           "thisisatestkey",
				Description:   "Example key",
				ExpirySeconds: new(time.Duration(3600)),
			}
		},
		ProtoV5ProviderFactories: testProviderFactories(t),
		ProtoV6ProviderFactories: testEchoProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: testEphemeralTailnetKey,
				Check: resource.ComposeTestCheckFunc(
					// The key made it out of the ephemeral resource...
					resource.TestCheckResourceAttr("echo.test", "data.id", "test"),
					resource.TestCheckResourceAttr("echo.test", "data.key", "thisisatestkey"),
					resource.TestCheckResourceAttr("echo.test", "data.expiry", "3600"),
					resource.TestCheckResourceAttr("echo.test", "data.description", "Example key"),
					// ... and the configuration made it into the API request.
					checkCreateKeyRequest(func(req tailscale.CreateKeyRequest) error {
						if got, want := req.ExpirySeconds, int64(3600); got != want {
							return fmt.Errorf("expirySeconds = %d, want %d", got, want)
						}
						if req.Capabilities.Devices.Create.Reusable {
							return fmt.Errorf("reusable = true, want false")
						}
						if !req.Capabilities.Devices.Create.Ephemeral {
							return fmt.Errorf("ephemeral = false, want true")
						}
						if !req.Capabilities.Devices.Create.Preauthorized {
							return fmt.Errorf("preauthorized = false, want true")
						}
						if got, want := req.Capabilities.Devices.Create.Tags, []string{"tag:server"}; len(got) != 1 || got[0] != want[0] {
							return fmt.Errorf("tags = %v, want %v", got, want)
						}
						return nil
					}),
				),
			},
		},
	})
}

// TestProvider_TailscaleTailnetKeyEphemeralMinimalConfig checks that every
// optional attribute really is optional, in particular `tags`, which has no
// default here to fall back on.
func TestProvider_TailscaleTailnetKeyEphemeralMinimalConfig(t *testing.T) {
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_10_0),
		},
		PreCheck: func() {
			testServer.ResponseCode = http.StatusOK
			testServer.ResponseBody = tailscale.Key{
				ID:            "test",
				KeyType:       "auth",
				Key:           "thisisatestkey",
				ExpirySeconds: new(time.Duration(900)),
			}
		},
		ProtoV5ProviderFactories: testProviderFactories(t),
		ProtoV6ProviderFactories: testEchoProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
					ephemeral "tailscale_tailnet_key" "example_key" {
						expiry = 900
					}

					provider "echo" {
						data = ephemeral.tailscale_tailnet_key.example_key
					}

					resource "echo" "test" {}
				`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("echo.test", "data.key", "thisisatestkey"),
					checkCreateKeyRequest(func(req tailscale.CreateKeyRequest) error {
						if got := req.Capabilities.Devices.Create.Tags; len(got) != 0 {
							return fmt.Errorf("tags = %v, want empty", got)
						}
						return nil
					}),
				),
			},
		},
	})
}

// TestProvider_TailscaleTailnetKeyEphemeralRequiresExpiry checks the guardrail
// that stops keys nothing cleans up from being created with the API's 90 day
// default expiry.
func TestProvider_TailscaleTailnetKeyEphemeralRequiresExpiry(t *testing.T) {
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_10_0),
		},
		ProtoV5ProviderFactories: testProviderFactories(t),
		Steps: []resource.TestStep{
			{
				Config: `
					ephemeral "tailscale_tailnet_key" "example_key" {
						reusable = false
					}
				`,
				ExpectError: regexp.MustCompile(`The argument "expiry" is required`),
			},
		},
	})
}

// checkCreateKeyRequest runs check against the body of the last request the
// test server received, decoded as a key creation request.
func checkCreateKeyRequest(check func(tailscale.CreateKeyRequest) error) resource.TestCheckFunc {
	return func(*terraform.State) error {
		var req tailscale.CreateKeyRequest
		if err := json.Unmarshal(testServer.Body.Bytes(), &req); err != nil {
			return fmt.Errorf("decoding create key request %q: %w", testServer.Body.String(), err)
		}
		return check(req)
	}
}
