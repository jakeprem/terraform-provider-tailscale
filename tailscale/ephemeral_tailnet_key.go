// Copyright (c) David Bond, Tailscale Inc, & Contributors
// SPDX-License-Identifier: MIT

package tailscale

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"tailscale.com/client/tailscale/v2"
)

var (
	_ ephemeral.EphemeralResource              = &tailnetKeyEphemeralResource{}
	_ ephemeral.EphemeralResourceWithConfigure = &tailnetKeyEphemeralResource{}
)

type tailnetKeyEphemeralResourceModel struct {
	ID            types.String `tfsdk:"id"`
	Reusable      types.Bool   `tfsdk:"reusable"`
	Ephemeral     types.Bool   `tfsdk:"ephemeral"`
	Tags          types.Set    `tfsdk:"tags"`
	Preauthorized types.Bool   `tfsdk:"preauthorized"`
	Key           types.String `tfsdk:"key"`
	Expiry        types.Int64  `tfsdk:"expiry"`
	CreatedAt     types.String `tfsdk:"created_at"`
	ExpiresAt     types.String `tfsdk:"expires_at"`
	Description   types.String `tfsdk:"description"`
	UserID        types.String `tfsdk:"user_id"`
}

func NewTailnetKeyEphemeralResource() ephemeral.EphemeralResource {
	return &tailnetKeyEphemeralResource{}
}

// tailnetKeyEphemeralResource creates an auth key each time Terraform opens it,
// and returns the key without ever writing it to the plan or state.
//
// It deliberately implements neither Close nor Renew. A Tailscale auth key is
// not a lease that Terraform holds: it is handed off to a machine which
// registers with it at some later point, outside of Terraform's view. Revoking
// the key when Terraform closes the ephemeral resource would therefore break
// the cases this exists for, such as storing the key in a secret manager or
// passing it to a machine that has not finished booting by the time the apply
// completes. Tailscale also has no way to extend the lifetime of an existing
// key, so there is nothing for Renew to do.
//
// The consequence is that keys created here are not tracked by Terraform and
// are not cleaned up by it, and that a key is created during every run phase
// that needs one -- a `terraform plan` mints a key that is then thrown away.
// `expiry` is required (unlike on the managed resource, where it defaults to 90
// days) so that unused keys expire on their own.
type tailnetKeyEphemeralResource struct {
	EphemeralResourceBase
}

func (t *tailnetKeyEphemeralResource) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tailnet_key"
}

func (t *tailnetKeyEphemeralResource) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The tailnet_key ephemeral resource creates a pre-authentication key that can register new nodes without needing to sign in via a web browser, " +
			"without ever writing the key to Terraform's plan or state. See https://tailscale.com/kb/1085/auth-keys for more information.\n\n" +
			"Requires Terraform 1.10 or later.\n\n" +
			"~> **Warning** A new key is created every time Terraform needs its value, which includes `terraform plan` as well as `terraform apply`. " +
			"Keys created by this ephemeral resource are not recorded by Terraform and are never deleted by it, so a key that no run ended up using stays valid until it expires. " +
			"Keep `expiry` short, leave `reusable` at its default of `false`, and prefer `ephemeral = true` so that unused keys and the nodes they register clean themselves up.\n\n" +
			"-> **Note** Use `tailscale_tailnet_key` instead if you need Terraform to manage the key's lifecycle, for example to revoke it on `terraform destroy`. " +
			"That resource stores the key in Terraform state.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of the key.",
				Computed:    true,
			},
			"reusable": schema.BoolAttribute{
				Optional:    true,
				Description: "Indicates if the key is reusable or single-use. Defaults to `false`.",
			},
			"ephemeral": schema.BoolAttribute{
				Optional:    true,
				Description: "Indicates if the key is ephemeral, meaning that devices authenticated by it are removed shortly after they go offline. Defaults to `false`.",
			},
			"tags": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "List of tags to apply to the machines authenticated by the key.",
			},
			"preauthorized": schema.BoolAttribute{
				Optional:    true,
				Description: "Determines whether or not the machines authenticated by the key will be authorized for the tailnet by default. Defaults to `false`.",
			},
			"key": schema.StringAttribute{
				Description: "The authentication key.",
				Computed:    true,
				Sensitive:   true,
			},
			"expiry": schema.Int64Attribute{
				Required: true,
				Description: "The expiry of the key in seconds. This is required, and should be kept as short as the workload allows, " +
					"because keys created by this ephemeral resource are not deleted by Terraform.",
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
			"created_at": schema.StringAttribute{
				Description: "The creation timestamp of the key in RFC3339 format.",
				Computed:    true,
			},
			"expires_at": schema.StringAttribute{
				Description: "The expiry timestamp of the key in RFC3339 format.",
				Computed:    true,
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "A description of the key consisting of alphanumeric characters.",
				Validators: []validator.String{
					stringvalidator.LengthAtMost(50),
				},
			},
			"user_id": schema.StringAttribute{
				Description: "ID of the user who created this key, empty for keys created by OAuth clients.",
				Computed:    true,
			},
		},
	}
}

func (t *tailnetKeyEphemeralResource) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var config tailnetKeyEphemeralResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var createKeyRequest tailscale.CreateKeyRequest
	createKeyRequest.Capabilities.Devices.Create.Reusable = config.Reusable.ValueBool()
	createKeyRequest.Capabilities.Devices.Create.Ephemeral = config.Ephemeral.ValueBool()

	var tags []string
	resp.Diagnostics.Append(config.Tags.ElementsAs(ctx, &tags, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	createKeyRequest.Capabilities.Devices.Create.Tags = tags
	createKeyRequest.Capabilities.Devices.Create.Preauthorized = config.Preauthorized.ValueBool()
	createKeyRequest.ExpirySeconds = config.Expiry.ValueInt64()
	createKeyRequest.Description = config.Description.ValueString()

	key, err := t.Client.Keys().CreateAuthKey(ctx, createKeyRequest)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create key", fmt.Sprintf("Error creating tailnet key: %s", err.Error()))
		return
	}

	// Only the computed attributes are set here. The rest are already populated
	// from the configuration, and there is no state for them to drift against.
	config.ID = types.StringValue(key.ID)
	config.Key = types.StringValue(key.Key)
	config.CreatedAt = types.StringValue(key.Created.Format(time.RFC3339))
	config.ExpiresAt = types.StringValue(key.Expires.Format(time.RFC3339))
	config.UserID = types.StringValue(key.UserID)

	resp.Diagnostics.Append(resp.Result.Set(ctx, config)...)
}
