// Copyright (c) David Bond, Tailscale Inc, & Contributors
// SPDX-License-Identifier: MIT

package tailscale

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"tailscale.com/client/tailscale/v2"
)

// EphemeralResourceBase is a base struct for all Tailscale ephemeral resources.
//
// All ephemeral resources should extend this struct, then the authenticated
// [Client] will be available in their lifecycle methods.
type EphemeralResourceBase struct {
	Client *tailscale.Client
}

// Configure attaches the client to the ephemeral resource, so it can be used in
// the lifecycle methods.
func (e *EphemeralResourceBase) Configure(ctx context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*tailscale.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Ephemeral Resource Configure Type",
			fmt.Sprintf(
				"Expected *tailscale.Client, got: %T. Please report this error at https://github.com/tailscale/tailscale.",
				req.ProviderData),
		)
		return
	}

	e.Client = client
}
