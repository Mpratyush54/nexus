using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Nexus.Core;
using System.Text.Json;
using Windows.ApplicationModel.DataTransfer;

namespace Nexus.Pages;

public sealed partial class SettingsPage
{
    private readonly ComboBox _orgChoice = new() { PlaceholderText = "Choose an organization", MinWidth = 220 };
    private readonly StackPanel _orgDetails = new();
    private readonly TextBlock _orgStatus = new() { TextWrapping = TextWrapping.Wrap, FontSize = 12, Opacity = 0.65, Margin = new Thickness(0, 10, 0, 0) };
    private string _orgUser = "";
    private bool _orgLoading;
    private int _orgRequest;
    // Invite list deliberately redacts bearer codes. Retain only codes created
    // in this signed-in UI session; never persist them in preferences/logs.
    private readonly Dictionary<string, string> _createdInviteCodes = new();

    private void ClearOrganizationState()
    {
        ++_orgRequest;
        _orgLoading = true;
        _orgChoice.Items.Clear();
        _orgLoading = false;
        _orgDetails.Children.Clear();
        _createdInviteCodes.Clear();
        _orgUser = "";
        _orgStatus.Text = "Sign in to manage organizations and invitations.";
    }

    private UIElement BuildOrganizationSection()
    {
        var create = OrgAction("Create organization", CreateOrganizationAsync);
        var join = OrgAction("Join with code", JoinWithCodeAsync);
        var refresh = OrgAction("Refresh", RefreshOrganizationsAsync);
        _orgChoice.SelectionChanged += async (_, _) =>
        {
            if (!_orgLoading) await LoadOrganizationAsync();
        };
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(_orgChoice, "Organization");
        Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(refresh, "Refresh organizations");
        // Loaded when the section opens (the shell calls RefreshOrganizationsAsync).
        var section = SettingsGroup("Organizations & members",
            SettingRow(RowText("Organization", "Pick an organization to manage its members, invitations, and projects. Chats shared with an organization stay live; private snapshot shares stay version-limited."), Row(_orgChoice, refresh)),
            SettingRow(RowText("Create or join", "Start a new organization, or paste an invitation code or link someone sent you (for an organization or a single project)."), Row(join, create)));
        return new StackPanel { Children = { section, _orgStatus, _orgDetails } };
    }

    // Keep async button errors inside Settings instead of the app's global handler.
    private Button OrgAction(string label, Func<Task> action)
    {
        var button = new Button { Content = label };
        button.Click += async (_, _) =>
        {
            button.IsEnabled = false;
            try { await action(); }
            catch (Exception ex) { Notify(NxErrors.ForException("That didn't work. Try again.", ex, "orgs"), true); }
            finally { button.IsEnabled = true; }
        };
        return button;
    }

    private string _orgUserName = "";

    private string SelectedOrganization => (_orgChoice.SelectedItem as ComboBoxItem)?.Tag as string ?? "";

    private async Task RefreshOrganizationsAsync()
    {
        if (_orgLoading) return;
        _orgLoading = true;
        var request = ++_orgRequest;
        var selected = SelectedOrganization;
        _orgStatus.Text = "Loading organizations…";
        _orgDetails.Children.Clear();
        try
        {
            var auth = await Call(NxMethods.AuthStatus);
            if (request != _orgRequest) return;
            if (!auth.Ok || auth.Result is not { } account || NxJson.Text(account, "signed_in") != "true")
            {
                _orgChoice.Items.Clear();
                _orgUser = "";
                _createdInviteCodes.Clear();
                _orgStatus.Text = "Sign in to manage organizations and invitations.";
                return;
            }
            var user = NxJson.Text(account, "user_id");
            _orgUserName = NxJson.Text(account, "username");
            if (_orgUser != user) _createdInviteCodes.Clear();
            _orgUser = user;
            var response = await Call(NxMethods.OrgsList);
            if (request != _orgRequest) return;
            _orgChoice.Items.Clear();
            if (!response.Ok) { _orgStatus.Text = response.Error ?? "Could not load organizations."; return; }
            ComboBoxItem? next = null;
            foreach (var org in NxJson.Items(response.Result))
            {
                var id = NxJson.Text(org, "id");
                var choice = new ComboBoxItem { Content = NxJson.Text(org, "name"), Tag = id };
                _orgChoice.Items.Add(choice);
                if (id == selected) next = choice;
            }
            _orgChoice.SelectedIndex = next is null ? (_orgChoice.Items.Count > 0 ? 0 : -1) : _orgChoice.Items.IndexOf(next);
            _orgStatus.Text = _orgChoice.Items.Count == 0
                ? "No organizations yet. Create one, or join with a code someone sent you."
                : "";
        }
        finally { if (request == _orgRequest) _orgLoading = false; }
        if (SelectedOrganization.Length > 0) await LoadOrganizationAsync();
    }

    private static string RoleLabel(string role) => role.ToUpperInvariant() switch
    {
        "OWNER" => "Owner",
        "ADMIN" => "Admin",
        _ => "Member"
    };

    private async Task LoadOrganizationAsync()
    {
        var orgID = SelectedOrganization;
        var request = ++_orgRequest;
        _orgDetails.Children.Clear();
        if (orgID.Length == 0) return;
        _orgStatus.Text = "Loading members…";
        var response = await Call(NxMethods.OrgsGet, new { org_id = orgID });
        if (request != _orgRequest || orgID != SelectedOrganization) return;
        if (!response.Ok || response.Result is not { } detail)
        {
            _orgStatus.Text = response.Error ?? "Organization unavailable.";
            return;
        }
        var members = detail.TryGetProperty("members", out var list) ? NxJson.Items(list).ToList() : new List<JsonElement>();
        // Older servers list members by id only. Names then come from the
        // sharing recipients of an organization project (the same people,
        // named), and your own from your account.
        var names = new Dictionary<string, string>(StringComparer.OrdinalIgnoreCase);
        if (members.Any(m => NxJson.Text(m, "name") is var n && (n.Length == 0 || n == NxJson.Text(m, "user_id"))))
        {
            var orgProject = detail.TryGetProperty("projects", out var orgProjects) ? NxJson.Items(orgProjects).Select(p => NxJson.Text(p, "id")).FirstOrDefault(id => id.Length > 0) ?? "" : "";
            if (orgProject.Length > 0)
            {
                var people = await Call(NxMethods.SharingRecipients, new { project_id = orgProject });
                if (request != _orgRequest) return;
                if (people.Ok && people.Result is { } peopleBody && peopleBody.TryGetProperty("people", out var personList))
                    foreach (var person in NxJson.Items(personList))
                        if (NxJson.Text(person, "name") is { Length: > 0 } personName && personName != NxJson.Text(person, "user_id"))
                            names[NxJson.Text(person, "user_id")] = personName;
            }
            if (_orgUserName.Length > 0 && _orgUser.Length > 0) names[_orgUser] = _orgUserName;
        }
        var ownRole = members.Where(m => NxJson.Text(m, "user_id") == _orgUser)
            .Select(m => NxJson.Text(m, "role")).FirstOrDefault() ?? "MEMBER";
        var owner = ownRole == "OWNER";
        var manages = owner || ownRole == "ADMIN";
        _orgStatus.Text = $"{Nexus.Core.FriendlyTime.Count(members.Count, "member")} · You are {RoleLabel(ownRole).ToLowerInvariant()}" + (_orgUser.Length == 0 ? " (sign in again to confirm your role)" : "");
        var orgName = (_orgChoice.SelectedItem as ComboBoxItem)?.Content as string ?? "this organization";
        var orgActions = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        if (manages) orgActions.Children.Add(OrgAction("Rename", () => RenameOrganizationAsync(orgID, orgName)));
        orgActions.Children.Add(OrgAction("Leave", () => LeaveOrganizationAsync(orgID, orgName)));
        if (owner)
        {
            var delete = OrgAction("Delete organization", () => DeleteOrganizationAsync(orgID, orgName));
            delete.Foreground = NexusPalette.Danger;
            orgActions.Children.Add(delete);
        }
        _orgDetails.Children.Add(SettingRow(RowText(orgName, "Everyone here can open the organization's projects. Members edit; owners and admins also manage people and projects."), orgActions));
        _orgDetails.Children.Add(GroupHeader("Members", 24));
        _orgDetails.Children.Add(SettingRow(
            RowText("Private chats stay private", "Organization membership does not automatically reveal private chats. Share a chat with the project's people or named people to grant access."),
            manages ? OrgAction("Add by email", () => InviteOrganizationAsync(orgID, owner)) : null));
        foreach (var member in members)
        {
            var userID = NxJson.Text(member, "user_id");
            var name = NxJson.Text(member, "name");
            if (name.Length == 0 || name == userID) name = names.GetValueOrDefault(userID, "");
            if (name.Length == 0) name = "Member";
            if (userID == _orgUser) name += " (you)";
            var role = NxJson.Text(member, "role");
            StackPanel? actions = null;
            // Your own row has no role or remove buttons: removing yourself
            // (or demoting the only owner) here would lock you out.
            if (manages && userID != _orgUser && (owner || role != "OWNER"))
            {
                var label = name;
                var change = OrgAction("Change role", () => ChangeOrganizationRoleAsync(orgID, userID, label, role, owner));
                var remove = OrgAction("Remove member", () => RemoveOrganizationMemberAsync(orgID, userID, label));
                Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(change, "Change role for " + label);
                Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(remove, "Remove " + label);
                actions = Row(change, remove);
            }
            _orgDetails.Children.Add(SettingRow(RowText(name, RoleLabel(role)), actions));
        }
        if (detail.TryGetProperty("projects", out var projects))
        {
            await RefreshProjectDataAsync();
            if (request != _orgRequest || orgID != SelectedOrganization) return;
            _orgDetails.Children.Add(GroupHeader("Organization projects", 24));
            var addExisting = OrgAction("Add a project", () => AddProjectToOrganizationAsync(orgID, orgName));
            var newHere = OrgAction("New project", () => NewProjectAsync(orgID));
            _orgDetails.Children.Add(SettingRow(RowText("Projects everyone here can open", "Add one of your projects, or start a new one in this organization."), Row(addExisting, newHere)));
            var rows = NxJson.Items(projects).ToList();
            if (rows.Count == 0) _orgDetails.Children.Add(NoteRow("No organization projects yet."));
            foreach (var project in rows)
            {
                var id = NxJson.Text(project, "id");
                var info = _projectList.FirstOrDefault(p => p.Id == id) ??
                    (ProjectInfo.From(project) is { } parsed ? parsed with { OrgId = orgID, OrgName = orgName, MyRole = manages ? "ADMIN" : "EDITOR" } : null);
                if (info is null) continue;
                var share = OrgAction("Share", () => ShareProjectAsync(info));
                Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(share, "Share " + info.Name);
                var open = OrgAction("Open chats", () => { OpenProjectInShell(info.Id); return Task.CompletedTask; });
                Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(open, "Open chats in " + info.Name);
                var more = new Button { Content = new FontIcon { Glyph = "\uE712", FontSize = 14 }, Padding = new Thickness(8, 6, 8, 6) };
                Microsoft.UI.Xaml.Automation.AutomationProperties.SetName(more, "More actions for " + info.Name);
                more.Flyout = ProjectMenu(info);
                var folders = info.Folders.Count > 0 ? "Folders here: " + string.Join(", ", info.Folders.Select(TeamsText.FolderName)) : "No folder linked on this computer";
                _orgDetails.Children.Add(SettingRow(RowText(info.Name, TeamsText.Members(info.MemberCount) + " · " + folders), Row(open, share, more)));
            }
        }
        if (!manages) return;
        var invites = await Call(NxMethods.OrgsInvites, new { org_id = orgID });
        if (request != _orgRequest || orgID != SelectedOrganization) return;
        _orgDetails.Children.Add(GroupHeader("Invitations", 24));
        if (!invites.Ok) { _orgDetails.Children.Add(NoteRow(invites.Error ?? "Invitations unavailable.")); return; }
        var pending = NxJson.Items(invites.Result).Where(i =>
            NxJson.Text(i, "accepted_at").Length == 0 && NxJson.Text(i, "revoked_at").Length == 0 &&
            (!DateTimeOffset.TryParse(NxJson.Text(i, "expires_at"), out var expiry) || expiry > DateTimeOffset.UtcNow)).ToList();
        if (pending.Count == 0) _orgDetails.Children.Add(NoteRow("No pending invitations."));
        foreach (var invite in pending)
        {
            var inviteID = NxJson.Text(invite, "id");
            var email = NxJson.Text(invite, "email");
            var token = _createdInviteCodes.GetValueOrDefault(inviteID, "");
            var actions = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
            if (token.Length > 0) actions.Children.Add(OrgAction("Copy invitation code", () =>
            {
                var data = new DataPackage(); data.SetText(token); Clipboard.SetContent(data);
                Notify("Invitation code copied. Share it only with the intended member.");
                return Task.CompletedTask;
            }));
            actions.Children.Add(OrgAction("Revoke", async () =>
            {
                if (!await ConfirmOrgAsync("Revoke invitation?", $"{email} will no longer be able to use this invitation.", "Revoke")) return;
                var result = await Call(NxMethods.OrgsInviteRevoke, new { org_id = orgID, invite_id = inviteID });
                Notify(result.Ok ? "Invitation revoked." : result.Error ?? "Could not revoke invitation.", !result.Ok);
                await LoadOrganizationAsync();
            }));
            _orgDetails.Children.Add(SettingRow(RowText(email, NxJson.Text(invite, "role").ToLowerInvariant()), actions));
        }
    }

    // Forms submit on Enter; confirmations of destructive actions default to Cancel.
    private ContentDialog OrgDialog(string title, UIElement content, string action, bool form = false) => new()
    {
        Title = title, Content = content, PrimaryButtonText = action, CloseButtonText = "Cancel",
        DefaultButton = form ? ContentDialogButton.Primary : ContentDialogButton.Close, XamlRoot = XamlRoot
    };

    private async Task<bool> ConfirmOrgAsync(string title, string text, string action) =>
        await OrgDialog(title, Line(text), action).ShowThemedAsync() == ContentDialogResult.Primary;

    private async Task CreateOrganizationAsync()
    {
        var name = new TextBox { Header = "Organization name", PlaceholderText = "For example: Acme", MaxLength = 120 };
        var dialog = OrgDialog("Create organization", name, "Create", form: true);
        dialog.IsPrimaryButtonEnabled = false;
        name.TextChanged += (_, _) => dialog.IsPrimaryButtonEnabled = !string.IsNullOrWhiteSpace(name.Text);
        if (await dialog.ShowThemedAsync() != ContentDialogResult.Primary) return;
        var result = await Call(NxMethods.OrgsCreate, new { name = name.Text.Trim() });
        Notify(result.Ok ? "Organization created. You are its owner." : result.Error ?? "Could not create organization.", !result.Ok);
        if (result.Ok) await RefreshOrganizationsAsync();
    }

    private static ComboBox OrganizationRoles(bool owner, string selected = "MEMBER")
    {
        var roles = new ComboBox { Header = "Role", HorizontalAlignment = HorizontalAlignment.Stretch };
        foreach (var role in owner ? new[] { "MEMBER", "ADMIN", "OWNER" } : new[] { "MEMBER", "ADMIN" }) roles.Items.Add(role);
        roles.SelectedItem = selected;
        return roles;
    }

    private async Task InviteOrganizationAsync(string orgID, bool owner)
    {
        var email = new TextBox { Header = "Email address", PlaceholderText = "teammate@example.com", MaxLength = 254 };
        var role = OrganizationRoles(owner);
        var dialog = OrgDialog("Add a teammate", new StackPanel { Spacing = 12, Width = 400, Children = { email, role, Hint("If they already use Nexus they're added right away. Otherwise you get a code to send them.") } }, "Add", form: true);
        dialog.IsPrimaryButtonEnabled = false;
        email.TextChanged += (_, _) => dialog.IsPrimaryButtonEnabled =
            System.Net.Mail.MailAddress.TryCreate(email.Text.Trim(), out var address) && address.Address == email.Text.Trim();
        if (await dialog.ShowThemedAsync() != ContentDialogResult.Primary) return;
        var address = email.Text.Trim();
        var result = await Call(NxMethods.OrgsMemberAdd, new { org_id = orgID, email = address, role = role.SelectedItem as string ?? "MEMBER" });
        if (!result.Ok || result.Result is not { } created)
        {
            Notify(TeamError(result), true);
            return;
        }
        if (NxJson.Text(created, "invited") == "true")
        {
            var invite = created.TryGetProperty("invite", out var i) ? i : default;
            var code = NxJson.Text(invite, "token");
            var id = NxJson.Text(invite, "id");
            if (id.Length > 0 && code.Length > 0) _createdInviteCodes[id] = code;
            await LoadOrganizationAsync();
            if (code.Length > 0)
            {
                var body = new StackPanel { Spacing = 12, Width = 420 };
                body.Children.Add(Line(NxJson.Text(created, "email_sent") == "true"
                    ? $"We emailed {address} an invitation. You can also send them this code."
                    : $"{address} doesn't have a Nexus account yet. Send them this code; they paste it under Join with code after signing in with that email."));
                body.Children.Add(CodeBox(code));
                await new ContentDialog { Title = "Invite sent — share this code", Content = body, CloseButtonText = "Done", DefaultButton = ContentDialogButton.Close, XamlRoot = XamlRoot }.ShowThemedAsync();
            }
            Notify($"Invitation sent to {address}.");
            return;
        }
        Notify($"Added {address} to the organization.");
        await LoadOrganizationAsync();
    }

    private async Task ChangeOrganizationRoleAsync(string orgID, string userID, string name, string current, bool owner)
    {
        var role = OrganizationRoles(owner, current);
        if (await OrgDialog($"Change role for {name}", role, "Save role", form: true).ShowThemedAsync() != ContentDialogResult.Primary) return;
        var selected = role.SelectedItem as string ?? current;
        if (selected == current) return;
        var result = await Call(NxMethods.OrgsMemberRole, new { org_id = orgID, user_id = userID, role = selected });
        Notify(result.Ok ? "Member role updated." : result.Error ?? "Could not change member role.", !result.Ok);
        await LoadOrganizationAsync();
    }

    private async Task RemoveOrganizationMemberAsync(string orgID, string userID, string name)
    {
        if (!await ConfirmOrgAsync("Remove organization member?", $"Remove {name} from this organization? Private chat ownership is not transferred by this action.", "Remove member")) return;
        var result = await Call(NxMethods.OrgsMemberRemove, new { org_id = orgID, user_id = userID });
        Notify(result.Ok ? "Member removed." : result.Error ?? "Could not remove member.", !result.Ok);
        if (result.Ok) await RefreshOrganizationsAsync();
    }

    private async Task RenameOrganizationAsync(string orgID, string current)
    {
        var name = new TextBox { Header = "Organization name", Text = current, MaxLength = 200 };
        var dialog = OrgDialog("Rename organization", name, "Rename", form: true);
        dialog.IsPrimaryButtonEnabled = false;
        name.TextChanged += (_, _) => dialog.IsPrimaryButtonEnabled = name.Text.Trim().Length > 0 && name.Text.Trim() != current;
        if (await dialog.ShowThemedAsync() != ContentDialogResult.Primary) return;
        var result = await Call(NxMethods.OrgsRename, new { org_id = orgID, name = name.Text.Trim() });
        Notify(result.Ok ? $"Renamed to {name.Text.Trim()}." : TeamError(result), !result.Ok);
        if (result.Ok) { InvalidateSection("projects"); await RefreshOrganizationsAsync(); }
    }

    private async Task LeaveOrganizationAsync(string orgID, string name)
    {
        if (!await ConfirmOrgAsync($"Leave {name}?", $"You lose access to {name}'s projects unless someone added you to a project directly. Your own private chats stay yours.", "Leave")) return;
        var result = await Call(NxMethods.OrgsLeave, new { org_id = orgID });
        Notify(result.Ok ? $"You left {name}." : TeamError(result), !result.Ok);
        if (result.Ok) { await RefreshOrganizationsAsync(); await ProjectsChangedAsync(); }
    }

    private async Task DeleteOrganizationAsync(string orgID, string name)
    {
        var confirm = new TextBox { Header = $"Type “{name}” to confirm", PlaceholderText = name };
        var body = new StackPanel { Spacing = 12, Width = 420 };
        body.Children.Add(Line($"Deleting {name} removes its members and pending invitations. Its projects aren't deleted: each becomes a personal project of the person who created it, and everyone else loses access. This can't be undone."));
        body.Children.Add(confirm);
        var dialog = OrgDialog($"Delete {name}?", body, "Delete organization");
        dialog.IsPrimaryButtonEnabled = false;
        confirm.TextChanged += (_, _) => dialog.IsPrimaryButtonEnabled = string.Equals(confirm.Text.Trim(), name, StringComparison.OrdinalIgnoreCase);
        if (await dialog.ShowThemedAsync() != ContentDialogResult.Primary) return;
        var result = await Call(NxMethods.OrgsDelete, new { org_id = orgID, confirm = true });
        var moved = result.Ok && result.Result is { } r ? NxJson.Text(r, "projects_made_personal") : "";
        Notify(result.Ok ? $"Deleted {name}." + (moved is { Length: > 0 } and not "0" ? $" {moved} project(s) became personal." : "") : TeamError(result), !result.Ok);
        if (result.Ok) { await RefreshOrganizationsAsync(); await ProjectsChangedAsync(); }
    }

    // Add one of your projects (where you're an owner or admin) to this organization.
    private async Task AddProjectToOrganizationAsync(string orgID, string orgName)
    {
        await RefreshProjectDataAsync();
        var candidates = _projectList.Where(p => p.OrgId != orgID && TeamsText.CanManage(p.MyRole)).OrderBy(p => p.Name, StringComparer.OrdinalIgnoreCase).ToList();
        if (candidates.Count == 0)
        {
            Notify("You don't have a project you can move here. Create a new one in this organization instead.", true);
            return;
        }
        var pick = new ComboBox { Header = "Project", HorizontalAlignment = HorizontalAlignment.Stretch };
        foreach (var p in candidates) pick.Items.Add(new ComboBoxItem { Content = TeamsText.FolderProject(p.Name, p.OrgName), Tag = p.Id });
        pick.SelectedIndex = 0;
        var explain = Hint("");
        void Explain()
        {
            var chosen = candidates.FirstOrDefault(p => p.Id == ((pick.SelectedItem as ComboBoxItem)?.Tag as string));
            explain.Text = chosen is null ? "" : TeamsText.MoveExplanation(chosen.Name, chosen.OrgName, orgName);
        }
        Explain();
        pick.SelectionChanged += (_, _) => Explain();
        var dialog = OrgDialog($"Add a project to {orgName}", new StackPanel { Spacing = 12, Width = 440, Children = { pick, explain } }, "Add to organization", form: true);
        if (await dialog.ShowThemedAsync() != ContentDialogResult.Primary) return;
        var id = (pick.SelectedItem as ComboBoxItem)?.Tag as string ?? "";
        var result = await Call(NxMethods.ProjectsSetOrg, new { project_id = id, org_id = orgID });
        Notify(result.Ok ? $"Added to {orgName}. Everyone there can open it now." : TeamError(result), !result.Ok);
        if (result.Ok) { await ProjectsChangedAsync(); await LoadOrganizationAsync(); }
    }
}
