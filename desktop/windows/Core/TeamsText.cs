#nullable enable
using System.Text.Json;
using System.Text.RegularExpressions;

namespace Nexus.Core;

/// One project as the Projects screen shows it (docs/teams-projects-api.md, "Project").
internal sealed record ProjectInfo(
    string Id,
    string Name,
    string OrgId,
    string OrgName,
    string MyRole,
    int MemberCount,
    IReadOnlyList<string> Folders)
{
    public bool Personal => OrgId.Length == 0;

    public static ProjectInfo? From(JsonElement project)
    {
        var id = NxJson.Text(project, "id", "project_id");
        if (id.Length == 0) return null;
        var name = NxJson.Text(project, "display_name", "folder_name", "name").Trim();
        if (name.Length == 0) name = "Unnamed project";
        var count = project.ValueKind == JsonValueKind.Object && project.TryGetProperty("member_count", out var n) && n.ValueKind == JsonValueKind.Number && n.TryGetInt32(out var value) ? value : 0;
        var folders = new List<string>();
        if (project.ValueKind == JsonValueKind.Object && project.TryGetProperty("workspaces", out var list) && list.ValueKind == JsonValueKind.Array)
            foreach (var workspace in list.EnumerateArray())
                if (NxJson.Text(workspace, "path") is { Length: > 0 } path && !folders.Contains(path, StringComparer.OrdinalIgnoreCase))
                    folders.Add(path);
        return new ProjectInfo(id, name, NxJson.Text(project, "org_id"), NxJson.Text(project, "org_name"),
            NxJson.Text(project, "my_role").ToUpperInvariant(), count, folders);
    }
}

/// A heading in the project list ("Personal" or one team) and its projects.
internal sealed record ProjectGroup(string OrgId, string Title, IReadOnlyList<ProjectInfo> Projects)
{
    public bool Personal => OrgId.Length == 0;
}

/// <summary>
/// Words and rules for teams & projects in the desktop app: grouping,
/// roles, access sentences, folder states and the error-code → sentence
/// mapping. Pure, so it is unit tested (ProjectScope.Tests/TeamsTextTests).
/// </summary>
internal static partial class TeamsText
{
    /// Personal first, then each team by name; projects by name inside a group.
    /// Teams you belong to without projects still get a (empty) group when listed in <paramref name="orgs"/>.
    public static IReadOnlyList<ProjectGroup> Group(IEnumerable<ProjectInfo> projects, IEnumerable<(string Id, string Name)>? orgs = null)
    {
        var list = projects.ToList();
        var groups = new List<ProjectGroup>
        {
            new("", "Personal", list.Where(p => p.Personal).OrderBy(p => p.Name, StringComparer.OrdinalIgnoreCase).ToList())
        };
        var teams = new Dictionary<string, string>(StringComparer.OrdinalIgnoreCase);
        foreach (var project in list.Where(p => !p.Personal))
            if (!teams.ContainsKey(project.OrgId)) teams[project.OrgId] = project.OrgName.Length > 0 ? project.OrgName : "Organization";
        foreach (var (id, name) in orgs ?? Enumerable.Empty<(string, string)>())
            if (id.Length > 0) teams[id] = name.Length > 0 ? name : teams.GetValueOrDefault(id, "Organization");
        foreach (var (id, name) in teams.OrderBy(t => t.Value, StringComparer.OrdinalIgnoreCase))
            groups.Add(new ProjectGroup(id, name, list.Where(p => string.Equals(p.OrgId, id, StringComparison.OrdinalIgnoreCase))
                .OrderBy(p => p.Name, StringComparer.OrdinalIgnoreCase).ToList()));
        return groups;
    }

    public static string RoleLabel(string role) => (role ?? "").Trim().ToUpperInvariant() switch
    {
        "OWNER" => "Owner",
        "ADMIN" => "Admin",
        "EDITOR" => "Editor",
        "VIEWER" => "Viewer",
        "MEMBER" => "Member",
        "" => "Member",
        var custom => char.ToUpperInvariant(custom[0]) + custom[1..].ToLowerInvariant()
    };

    /// What a project role may do, in one line.
    public static string RoleHelp(string role) => (role ?? "").Trim().ToUpperInvariant() switch
    {
        "OWNER" => "Can do everything, including deleting the project",
        "ADMIN" => "Can share, rename and manage people",
        "EDITOR" => "Can read and add chats and memories",
        "VIEWER" => "Can read chats and memories",
        _ => "Custom role"
    };

    /// Roles you can hand out on a project.
    public static IReadOnlyList<string> ProjectRoles(string myRole) =>
        CanManage(myRole) ? new[] { "EDITOR", "VIEWER", "ADMIN" } : new[] { "EDITOR", "VIEWER" };

    /// Owners and admins share, rename and move projects.
    public static bool CanManage(string myRole) => (myRole ?? "").ToUpperInvariant() is "OWNER" or "ADMIN";

    public static string Members(int count) => count switch
    {
        <= 0 => "Just you",
        1 => "Just you",
        _ => count + " people"
    };

    /// Who can open a project, in one sentence.
    public static string Access(string orgName) => orgName.Length > 0
        ? $"Everyone in {orgName} can open it, plus anyone you add."
        : "Only you and the people you add can open it.";

    /// The one-line consequence of moving a project to a team or making it personal.
    public static string MoveExplanation(string projectName, string fromOrg, string toOrg)
    {
        if (toOrg.Length > 0)
            return $"Everyone in {toOrg} will be able to open {projectName} (members as editors, organization admins as admins). People you added stay."
                + (fromOrg.Length > 0 && !string.Equals(fromOrg, toOrg, StringComparison.Ordinal) ? $" {fromOrg} members lose access unless you added them." : "");
        return fromOrg.Length > 0
            ? $"Only you and people added to {projectName} directly will have access. Members of {fromOrg} lose access."
            : $"{projectName} is already personal.";
    }

    /// What deleting removes, so the confirmation says it plainly.
    public static string DeleteExplanation(string projectName, string orgName) =>
        $"This permanently deletes {projectName} for everyone" + (orgName.Length > 0 ? $" in {orgName}" : "") +
        ": its chats, memories, members, invitations and folder links. Files on your computer aren't touched. This can't be undone.";

    /// The state chip of a monitored folder.
    public static string FolderState(string state) => (state ?? "").Trim().ToLowerInvariant() switch
    {
        "monitoring" => "Saving chats",
        "connecting" => "Connecting…",
        "needs attention" or "needs_attention" => "Needs attention",
        "needs_access" => "Needs access",
        "unavailable" => "Folder not found",
        "paused" => "Paused",
        "" => "",
        var other => char.ToUpperInvariant(other[0]) + other[1..]
    };

    /// "App · Acme" / "App · Personal" for a folder's project line.
    public static string FolderProject(string projectName, string orgName) =>
        projectName.Length == 0 ? "" : projectName + " · " + (orgName.Length > 0 ? orgName : "Personal");

    /// The needs_access explanation for a folder whose project the person can't open.
    public static string NeedsAccess(string projectName) => projectName.Length > 0
        ? $"This folder belongs to your teammate's project “{projectName}”. Ask an owner to add you, or save it to a project of your own."
        : "This folder belongs to a project you can't open. Ask its owner to add you, or save it to a project of your own.";

    /// The body under the needs_access heading (the heading already names the project).
    public const string NeedsAccessBody = "Ask an owner to add you, or save this folder's chats to a project of your own. Nexus keeps checking and starts saving as soon as you're added.";

    /// The result of accepting an invitation code (invites.accept).
    public static string Joined(JsonElement? result)
    {
        if (result is not { } body || body.ValueKind != JsonValueKind.Object) return "You're in.";
        if (NxJson.Text(body, "kind") == "project")
        {
            var name = NxJson.Text(body, "project_name");
            if (name.Length == 0 && body.TryGetProperty("project", out var project)) name = ProjectInfo.From(project)?.Name ?? "";
            return name.Length > 0 ? $"You now have access to {name}." : "You now have access to the project.";
        }
        var org = NxJson.Text(body, "org_name");
        return org.Length > 0 ? $"You joined {org}." : "You joined the organization.";
    }

    /// <summary>
    /// The sentence for a failed teams & projects call. Prefers the server's
    /// stable reason, then the HTTP status, then the already-friendly text
    /// from NxErrors; never raw JSON or engine text.
    /// </summary>
    /// <param name="code">error_code from nx_call ("" when none).</param>
    /// <param name="status">HTTP status (0 when the error was local).</param>
    /// <param name="friendly">NxResponse.Error (already a plain sentence).</param>
    /// <param name="raw">NxResponse.RawError, for the masked email of an email mismatch.</param>
    public static string Error(string? code, int status, string? friendly, string? raw = null)
    {
        switch ((code ?? "").Trim().ToLowerInvariant())
        {
            case "invalid_request": return "Some details are missing or not valid. Check them and try again.";
            case "not_project_member": return "You don't have access to this project. Ask its owner to add you.";
            case "insufficient_role": return "Your role doesn't allow this. Ask a project owner or admin to do it.";
            case "not_org_member": return "You're not a member of that organization.";
            case "project_not_found": return "This project no longer exists. It may have been deleted.";
            case "org_not_found": return "This organization no longer exists.";
            case "invite_not_found": return "That code doesn't match any invitation. Check that you copied all of it.";
            case "invite_revoked": return "This invitation was withdrawn. Ask for a new one.";
            case "invite_expired": return "This invitation has expired (they last 14 days). Ask for a new one.";
            case "invite_used": return "This invitation was already used. If that was you, you already have access.";
            case "invite_email_mismatch":
                var masked = MaskedEmail().Match(raw ?? "") is { Success: true } hit ? hit.Groups[1].Value : "";
                return masked.Length > 0
                    ? $"This invitation was sent to {masked}. Sign in to Nexus with that email to accept it."
                    : "This invitation was sent to a different email. Sign in to Nexus with that email to accept it.";
            case "last_owner": return "You're the only owner. Make someone else an owner first, or delete the organization.";
            case "account_lookup_unavailable": return "Nexus couldn't look up that email right now. Try again in a moment.";
            case "unsupported": return NxErrors.UnsupportedMessage;
        }
        var text = (friendly ?? "").Trim();
        switch (status)
        {
            case 401: return NxErrors.SignedOutMessage;
            case 403: return "You don't have permission to do that. Ask a project owner or admin.";
            case 404: return "That no longer exists. Refresh to see the latest.";
            case 409: return "That conflicts with a recent change. Refresh and try again.";
            case 410: return "That invitation is no longer valid. Ask for a new one.";
            case 501: return NxErrors.UnsupportedMessage;
            case >= 500: return "The Nexus server ran into a problem. Try again in a moment.";
        }
        if (text.Length == 0) return "That didn't work. Try again.";
        // Already a plain sentence from NxErrors.Friendly (or a local check);
        // the server's own "(ref …)" stays so a report can find it.
        return text.StartsWith('{') ? "That didn't work. Try again." : text;
    }

    [GeneratedRegex(@"sent to ([^\s@]+@[^\s]+?)\.?(?:\s|$)")]
    private static partial Regex MaskedEmail();

    /// The invitation code from what someone pasted: a bare code, or an
    /// invite link such as https://app/app/org?invite=<code> (portal emails).
    public static string InviteCode(string? pasted)
    {
        var text = (pasted ?? "").Trim().Trim('"', '\'', '<', '>');
        var at = text.IndexOf("invite=", StringComparison.OrdinalIgnoreCase);
        if (at >= 0)
        {
            text = text[(at + "invite=".Length)..];
            var end = text.IndexOfAny(new[] { '&', '#', ' ', '/' });
            if (end >= 0) text = text[..end];
            text = Uri.UnescapeDataString(text);
        }
        return text.Trim();
    }

    /// A long folder path shortened in the middle for one line:
    /// "C:\Users\me\…\repos\app". Short paths come back unchanged.
    public static string ShortPath(string path, int max = 64)
    {
        var p = (path ?? "").Trim();
        if (p.Length <= max) return p;
        var sep = p.Contains('\\') ? '\\' : '/';
        var parts = p.Split(sep);
        if (parts.Length < 4) return "…" + p[^(max - 1)..];
        var head = parts[0] + sep + parts[1];
        var tail = parts[^1];
        for (var i = parts.Length - 2; i > 1; i--)
        {
            var next = parts[i] + sep + tail;
            if (head.Length + 3 + next.Length > max) break;
            tail = next;
        }
        return head + sep + "…" + sep + tail;
    }

    /// "expires in 13 days" / "expires tomorrow" / "expires today" / "expired".
    public static string Expires(DateTimeOffset at, DateTimeOffset now)
    {
        var left = at - now;
        if (left <= TimeSpan.Zero) return "expired";
        var days = (int)Math.Floor(left.TotalDays);
        return days switch
        {
            0 => "expires today",
            1 => "expires tomorrow",
            _ => $"expires in {days} days"
        };
    }

    /// Initials for a project or team badge.
    public static string Initials(string name)
    {
        var words = (name ?? "").Split(new[] { ' ', '-', '_', '.', '·' }, StringSplitOptions.RemoveEmptyEntries);
        var letters = words.Length switch
        {
            0 => "?",
            1 => new string(words[0].Where(char.IsLetterOrDigit).Take(2).ToArray()),
            _ => string.Concat(words.Take(2).Select(w => w[0]))
        };
        return letters.Length > 0 ? letters.ToUpperInvariant() : "?";
    }

    /// A folder's last path segment ("C:\src\app" → "app").
    public static string FolderName(string path)
    {
        var trimmed = (path ?? "").TrimEnd('\\', '/');
        var cut = Math.Max(trimmed.LastIndexOf('\\'), trimmed.LastIndexOf('/'));
        var name = cut >= 0 ? trimmed[(cut + 1)..] : trimmed;
        return name.Length > 0 ? name : trimmed;
    }
}
