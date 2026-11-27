package discord

import (
	"context"
	"errors"
	"slices"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
)

// CheckHistory distinguishes an empty channel from an empty response caused by missing permissions.
func (c *Client) CheckHistory(ctx context.Context, ch Channel) error {
	channel, err := c.guildChannel(ctx, ch.GuildID, ch.ID)
	if err != nil {
		return err
	}
	parent := channel
	thread, isThread := channel.(api.GuildThread)
	if isThread && channel.ParentID() != nil {
		parent, err = c.guildChannel(ctx, ch.GuildID, *channel.ParentID())
		if err != nil {
			return err
		}
	}

	opts := rest.WithCtx(ctx)
	member, err := c.bot.Rest.GetMember(ch.GuildID, c.Self(), opts)
	if err != nil {
		return safeError(err)
	}
	guild, err := c.bot.Rest.GetGuild(ch.GuildID, false, opts)
	if err != nil {
		return safeError(err)
	}
	roles, err := c.bot.Rest.GetRoles(ch.GuildID, opts)
	if err != nil {
		return safeError(err)
	}
	permissions := permissionsIn(parent, *member, guild.OwnerID, roles)
	if permissions.Missing(api.PermissionViewChannel, api.PermissionReadMessageHistory) {
		return errors.New("Discord Bot needs View Channel and Read Message History")
	}
	if isThread && thread.Type() == api.ChannelTypeGuildPrivateThread && permissions.Missing(api.PermissionManageThreads) {
		if _, err = c.bot.Rest.GetThreadMember(ch.ID, c.Self(), false, opts); err != nil {
			return safeError(err)
		}
	}
	return nil
}

func permissionsIn(ch api.GuildChannel, member api.Member, owner ID, roles []api.Role) api.Permissions {
	if member.User.ID == owner {
		return api.PermissionsAll
	}
	var permissions api.Permissions
	for _, role := range roles {
		if role.ID == ch.GuildID() || slices.Contains(member.RoleIDs, role.ID) {
			permissions |= role.Permissions
		}
	}
	if permissions.Has(api.PermissionAdministrator) {
		return api.PermissionsAll
	}

	overwrites := ch.PermissionOverwrites()
	if everyone, ok := overwrites.Role(ch.GuildID()); ok {
		permissions = (permissions &^ everyone.Deny) | everyone.Allow
	}
	var allow, deny api.Permissions
	for _, id := range member.RoleIDs {
		if id != ch.GuildID() {
			if overwrite, ok := overwrites.Role(id); ok {
				allow |= overwrite.Allow
				deny |= overwrite.Deny
			}
		}
	}
	permissions = (permissions &^ deny) | allow
	if user, ok := overwrites.Member(member.User.ID); ok {
		permissions = (permissions &^ user.Deny) | user.Allow
	}
	return permissions
}
