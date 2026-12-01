using System.Text.Json;
using Nexus.Core;
using Xunit;

public class TeamsTextTests
{
    private static ProjectInfo Project(string json) => ProjectInfo.From(JsonDocument.Parse(json).RootElement)!;

    [Fact]
    public void ParsesTheProjectShape()
    {
        var p = Project("""
            {"id":"p1","display_name":"App","folder_name":"app","org_id":"o1","org_name":"Acme","my_role":"admin",
             "member_count":3,"workspaces":[{"machine_id":"h","path":"C:\\src\\app"},{"machine_id":"h2","path":"c:\\SRC\\app"}]}
            """);
        Assert.Equal("App", p.Name);
        Assert.Equal("ADMIN", p.MyRole);
        Assert.Equal(3, p.MemberCount);
        Assert.False(p.Personal);
        Assert.Single(p.Folders);
    }

    [Fact]
    public void FallsBackToTheFolderNameAndSkipsRowsWithoutId()
    {
        Assert.Equal("app", Project("""{"id":"p","folder_name":"app"}""").Name);
        Assert.Null(ProjectInfo.From(JsonDocument.Parse("""{"display_name":"x"}""").RootElement));
        Assert.True(Project("""{"id":"p"}""").Personal);
        Assert.Empty(Project("""{"id":"p"}""").Folders);
    }

    [Fact]
    public void GroupsPersonalFirstThenTeamsByName()
    {
        var projects = new[]
        {
            Project("""{"id":"1","display_name":"zeta","org_id":"b","org_name":"Beta"}"""),
            Project("""{"id":"2","display_name":"Alpha"}"""),
            Project("""{"id":"3","display_name":"api","org_id":"a","org_name":"acme"}"""),
            Project("""{"id":"4","display_name":"web","org_id":"b","org_name":"Beta"}"""),
            Project("""{"id":"5","display_name":"Mine"}"""),
        };
        var groups = TeamsText.Group(projects, new[] { ("c", "Cobalt") });
        Assert.Equal(new[] { "Personal", "acme", "Beta", "Cobalt" }, groups.Select(g => g.Title));
        Assert.Equal(new[] { "Alpha", "Mine" }, groups[0].Projects.Select(p => p.Name));
        Assert.Equal(new[] { "web", "zeta" }, groups[2].Projects.Select(p => p.Name));
        Assert.Empty(groups[3].Projects);
        Assert.True(groups[0].Personal);
    }

    [Theory]
    [InlineData("invite_expired", 410, "expired")]
    [InlineData("invite_revoked", 410, "withdrawn")]
    [InlineData("invite_used", 409, "already used")]
    [InlineData("invite_not_found", 404, "doesn't match")]
    [InlineData("last_owner", 409, "only owner")]
    [InlineData("insufficient_role", 403, "role doesn't allow")]
    [InlineData("not_project_member", 403, "don't have access")]
    [InlineData("project_not_found", 404, "no longer exists")]
    [InlineData("account_lookup_unavailable", 503, "Try again")]
    public void MapsEveryReasonToASentence(string code, int status, string expected)
    {
        var message = TeamsText.Error(code, status, "raw {\"error\":1}");
        Assert.Contains(expected, message);
        Assert.DoesNotContain("{", message);
    }

    [Fact]
    public void EmailMismatchKeepsTheMaskedAddress()
    {
        var raw = "This invite was sent to b***@acme.dev. Sign in with that email to accept it. (ref 9R2NJ1KAJTV8)";
        Assert.Equal("This invitation was sent to b***@acme.dev. Sign in to Nexus with that email to accept it.",
            TeamsText.Error("invite_email_mismatch", 403, raw, raw));
        Assert.Contains("different email", TeamsText.Error("invite_email_mismatch", 403, null, null));
    }

    [Fact]
    public void FallsBackToStatusThenToTheFriendlySentence()
    {
        Assert.Contains("permission", TeamsText.Error("", 403, "403 Forbidden"));
        Assert.Contains("server ran into a problem", TeamsText.Error(null, 500, "boom"));
        Assert.Equal(NxErrors.SignedOutMessage, TeamsText.Error("", 401, "x"));
        Assert.Equal("Nexus isn't monitoring C:\\x yet.", TeamsText.Error("", 0, "Nexus isn't monitoring C:\\x yet."));
        Assert.Equal("That didn't work. Try again.", TeamsText.Error("", 0, "{\"ok\":false}"));
        Assert.Equal("That didn't work. Try again.", TeamsText.Error("", 0, ""));
    }

    [Theory]
    [InlineData("OWNER", "Owner")]
    [InlineData("admin", "Admin")]
    [InlineData("EDITOR", "Editor")]
    [InlineData("VIEWER", "Viewer")]
    [InlineData("", "Member")]
    [InlineData("REVIEWER", "Reviewer")]
    public void LabelsRoles(string role, string label) => Assert.Equal(label, TeamsText.RoleLabel(role));

    [Fact]
    public void OnlyOwnersAndAdminsManageAndGrantAdmin()
    {
        Assert.True(TeamsText.CanManage("OWNER"));
        Assert.True(TeamsText.CanManage("admin"));
        Assert.False(TeamsText.CanManage("EDITOR"));
        Assert.Contains("ADMIN", TeamsText.ProjectRoles("OWNER"));
        Assert.DoesNotContain("ADMIN", TeamsText.ProjectRoles("EDITOR"));
        Assert.Equal("EDITOR", TeamsText.ProjectRoles("ADMIN")[0]);
    }

    [Theory]
    [InlineData("monitoring", "Saving chats")]
    [InlineData("needs_access", "Needs access")]
    [InlineData("needs attention", "Needs attention")]
    [InlineData("unavailable", "Folder not found")]
    [InlineData("paused", "Paused")]
    public void NamesFolderStates(string state, string chip) => Assert.Equal(chip, TeamsText.FolderState(state));

    [Fact]
    public void SaysWhoGetsAccess()
    {
        Assert.Equal("App · Acme", TeamsText.FolderProject("App", "Acme"));
        Assert.Equal("App · Personal", TeamsText.FolderProject("App", ""));
        Assert.Contains("Everyone in Acme", TeamsText.Access("Acme"));
        Assert.StartsWith("Only you", TeamsText.Access(""));
        Assert.Contains("Everyone in Acme will be able to open App", TeamsText.MoveExplanation("App", "", "Acme"));
        Assert.Contains("Beta members lose access", TeamsText.MoveExplanation("App", "Beta", "Acme"));
        Assert.Contains("Members of Acme lose access", TeamsText.MoveExplanation("App", "Acme", ""));
        Assert.Contains("everyone in Acme", TeamsText.DeleteExplanation("App", "Acme"));
        Assert.Contains("teammate's project “Secret”", TeamsText.NeedsAccess("Secret"));
    }

    [Fact]
    public void DescribesAcceptedInvitations()
    {
        JsonElement Parse(string s) => JsonDocument.Parse(s).RootElement;
        Assert.Equal("You joined Acme.", TeamsText.Joined(Parse("""{"kind":"org","org_name":"Acme"}""")));
        Assert.Equal("You now have access to App.", TeamsText.Joined(Parse("""{"kind":"project","project_name":"App"}""")));
        Assert.Equal("You now have access to Web.", TeamsText.Joined(Parse("""{"kind":"project","project":{"id":"p","display_name":"Web"}}""")));
        Assert.Equal("You're in.", TeamsText.Joined(null));
    }

    [Fact]
    public void ExpiryAndNames()
    {
        var now = new DateTimeOffset(2026, 12, 1, 12, 0, 0, TimeSpan.Zero);
        Assert.Equal("expires in 13 days", TeamsText.Expires(now.AddDays(13.5), now));
        Assert.Equal("expires tomorrow", TeamsText.Expires(now.AddDays(1.2), now));
        Assert.Equal("expires today", TeamsText.Expires(now.AddHours(3), now));
        Assert.Equal("expired", TeamsText.Expires(now.AddHours(-1), now));
        Assert.Equal("app", TeamsText.FolderName("C:\\src\\app\\"));
        Assert.Equal("MA", TeamsText.Initials("Mobile app"));
        Assert.Equal("Just you", TeamsText.Members(1));
        Assert.Equal("3 people", TeamsText.Members(3));
    }

    [Theory]
    [InlineData("abc123", "abc123")]
    [InlineData("  abc123 ", "abc123")]
    [InlineData("https://nexus.example/app/org?invite=abc123", "abc123")]
    [InlineData("https://nexus.example/app/org?invite=abc123&x=1#top", "abc123")]
    [InlineData("<https://nexus.example/app/org?INVITE=ab%2Bc>", "ab+c")]
    public void AcceptsACodeOrAnInviteLink(string pasted, string code) => Assert.Equal(code, TeamsText.InviteCode(pasted));

    [Fact]
    public void ShortensLongPathsInTheMiddle()
    {
        Assert.Equal("/src/app", TeamsText.ShortPath("/src/app"));
        var path = "/home/someone/AppData/Local/Temp/deep/deeper/deepest/repos/teamapp";
        var shortened = TeamsText.ShortPath(path, 40);
        Assert.True(shortened.Length <= 40, shortened);
        Assert.StartsWith("/home/", shortened);
        Assert.Contains("/…/", shortened);
        Assert.EndsWith("/repos/teamapp", shortened);
    }
}
