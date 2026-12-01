using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Controls.Primitives;
using Microsoft.UI.Xaml.Media;
using Nexus.Core;
using System.Text.Json;
using Windows.ApplicationModel.DataTransfer;

namespace Nexus.Pages;

// Settings › Projects: every project you can open, grouped Personal / each
// organization, with New project, Share, Rename, Move, Link a folder and
// Delete. The same dialogs serve Organizations and Workspaces & capture.
// API: docs/teams-projects-api.md. Words and rules: Core/TeamsText.cs.
public sealed partial class SettingsPage
{
    private readonly StackPanel _projectsHost = new() { Spacing = 0 };
    private List<ProjectInfo> _projectList = new();
    // Teams you belong to: (id, name, your role). From orgs.list.
    private List<(string Id, string Name, string Role)> _teams = new();
    private string _meId = "";
    private bool _projectsLoaded;
    private int _projectsRequest;
    // "new" when the switcher asked for New project…; run once the list is in.
    private string _projectsPending = "";

    private UIElement BuildProjectsSection()
    {
        var create = TeamAction("New project", NewProjectAsync, accent: true, glyph: "");
        var join = TeamAction("Join with code", JoinWithCodeAsync, glyph: "");
        AutomationProperties.SetName(create, "New project");
        var intro = SettingRow(
            RowText("Projects keep your chats and memories together",
                "Link a folder and Nexus saves what your agents do there to its project. Put a project in an organization, or share it with people, to work on it together."),
            Row(join, create));
        _projectsHost.Children.Add(Skeleton.Cards(3));
        return new StackPanel { Children = { intro, _projectsHost } };
    }

    // Async button work stays inside Settings; the button is busy meanwhile.
    private Button TeamAction(string label, Func<Task> action, bool accent = false, string glyph = "")
    {
        object content = label;
        if (glyph.Length > 0)
        {
            var stack = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
            stack.Children.Add(new FontIcon { Glyph = glyph, FontSize = 12 });
            stack.Children.Add(new TextBlock { Text = label });
            content = stack;
        }
        var button = new Button { Content = content };
        AutomationProperties.SetName(button, label);
        if (accent) Accent(button);
        button.Click += async (_, _) =>
        {
            button.IsEnabled = false;
            try { await action(); }
            catch (Exception ex) { Notify(NxErrors.ForException("That didn't work. Try again.", ex, "projects"), true); }
            finally { button.IsEnabled = true; }
        };
        return button;
    }

    private static void Accent(Button button)
    {
        if (Application.Current.Resources.TryGetValue("AccentButtonStyle", out var style) && style is Style accent) button.Style = accent;
    }

    private static string TeamError(NxResponse response) =>
        TeamsText.Error(response.ErrorCode, response.Status, response.Error, response.RawError);

    // ---- Loading

    private async Task LoadProjectsSectionAsync()
    {
        var request = ++_projectsRequest;
        if (!_projectsLoaded)
        {
            _projectsHost.Children.Clear();
            _projectsHost.Children.Add(Skeleton.Cards(3));
        }
        var auth = await Call(NxMethods.AuthStatus);
        if (request != _projectsRequest) return;
        if (!auth.Ok || auth.Result is not { } account || NxJson.Text(account, "signed_in") != "true")
        {
            _projectsHost.Children.Clear();
            _projectsHost.Children.Add(StateView.Empty("", "Sign in to see your projects",
                "Projects live in your Nexus account so you can share them and use them on every computer.",
                "Sign in", () => ShowSection("account"), primary: true));
            _projectsLoaded = false;
            return;
        }
        _meId = NxJson.Text(account, "user_id");
        var projects = await FetchProjectDataAsync();
        if (request != _projectsRequest) return;
        if (!projects.Ok)
        {
            _projectsHost.Children.Clear();
            _projectsHost.Children.Add(StateView.Error("Projects didn't load", TeamError(projects), () => _ = LoadSectionAsync("projects", force: true), "Projects are taking a moment…"));
            return;
        }
        RenderProjects();
        _projectsLoaded = true;
        if (_projectsPending == "new")
        {
            _projectsPending = "";
            await NewProjectAsync();
        }
    }

    // projects.list + orgs.list into _projectList / _teams; returns the projects call.
    private async Task<NxResponse> FetchProjectDataAsync()
    {
        var projectsTask = Core.CallAsync(NxMethods.ProjectsList);
        var orgsTask = Core.CallAsync(NxMethods.OrgsList);
        await Task.WhenAll(projectsTask, orgsTask);
        await UiThread.Resume(DispatcherQueue);
        var projects = projectsTask.Result;
        if (projects.Ok) _projectList = NxJson.Items(projects.Result).Select(ProjectInfo.From).OfType<ProjectInfo>().ToList();
        if (orgsTask.Result.Ok)
            _teams = NxJson.Items(orgsTask.Result.Result)
                .Select(o => (Id: NxJson.Text(o, "id"), Name: NxJson.Text(o, "name"), Role: NxJson.Text(o, "my_role", "role").ToUpperInvariant()))
                .Where(o => o.Id.Length > 0).ToList();
        return projects;
    }

    /// Fresh project and organization lists for a picker outside this section.
    private async Task<bool> RefreshProjectDataAsync()
    {
        if (_meId.Length == 0)
        {
            var auth = await Call(NxMethods.AuthStatus);
            if (auth.Ok && auth.Result is { } account) _meId = NxJson.Text(account, "user_id");
        }
        return (await FetchProjectDataAsync()).Ok;
    }

    private void RenderProjects()
    {
        _projectsHost.Children.Clear();
        if (_projectList.Count == 0 && _teams.Count == 0)
        {
            _projectsHost.Children.Add(StateView.Empty("", "No projects yet",
                "Create one, or link a folder where your agents work. Nexus then saves those chats and memories to the project.",
                "New project", () => _ = NewProjectAsync(), primary: true));
            return;
        }
        var cards = new List<UIElement>();
        foreach (var group in TeamsText.Group(_projectList, _teams.Select(t => (t.Id, t.Name))))
        {
            if (group.Personal && group.Projects.Count == 0 && _projectList.Count > 0) continue;
            _projectsHost.Children.Add(ProjectGroupHeader(group));
            if (group.Projects.Count == 0)
            {
                var empty = new TextBlock
                {
                    Text = group.Personal ? "No personal projects." : $"No projects in {group.Title} yet. Create one here, or move one of yours in.",
                    FontSize = 12.5, Opacity = 0.6, TextWrapping = TextWrapping.Wrap, Margin = new Thickness(2, 4, 0, 12)
                };
                _projectsHost.Children.Add(empty);
                continue;
            }
            foreach (var project in group.Projects)
            {
                var card = ProjectCard(project);
                cards.Add(card);
                _projectsHost.Children.Add(card);
            }
        }
        Motion.Stagger(cards, 26, 14);
    }

    private FrameworkElement ProjectGroupHeader(ProjectGroup group)
    {
        var title = new TextBlock { Text = group.Title, FontSize = 13, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold, VerticalAlignment = VerticalAlignment.Center };
        AutomationProperties.SetHeadingLevel(title, Microsoft.UI.Xaml.Automation.Peers.AutomationHeadingLevel.Level3);
        var row = new Grid { ColumnSpacing = 8, Margin = new Thickness(0, 18, 0, 8) };
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        row.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        row.Children.Add(new FontIcon { Glyph = group.Personal ? "" : "", FontSize = 13, Opacity = 0.7, VerticalAlignment = VerticalAlignment.Center });
        Grid.SetColumn(title, 1);
        row.Children.Add(title);
        var hint = new TextBlock
        {
            Text = group.Personal ? "Only you and people you add" : "Shared with everyone in the organization",
            FontSize = 12, Opacity = 0.5, VerticalAlignment = VerticalAlignment.Center, TextTrimming = TextTrimming.CharacterEllipsis
        };
        Grid.SetColumn(hint, 2);
        row.Children.Add(hint);
        if (!group.Personal && _teams.Any(t => t.Id == group.OrgId))
        {
            var add = new HyperlinkButton { Content = "New project here", FontSize = 12, Padding = new Thickness(6, 2, 6, 2) };
            AutomationProperties.SetName(add, "New project in " + group.Title);
            var orgId = group.OrgId;
            add.Click += async (_, _) => await NewProjectAsync(orgId);
            Grid.SetColumn(add, 3);
            row.Children.Add(add);
        }
        return row;
    }

    private static Border Pill(string text, bool accent = false)
    {
        return new Border
        {
            CornerRadius = new CornerRadius(999),
            Padding = new Thickness(8, 1, 8, 2),
            VerticalAlignment = VerticalAlignment.Center,
            Background = accent ? NexusPalette.AccentFill : NexusPalette.UserFill,
            BorderBrush = accent ? NexusPalette.AccentBorder : NexusPalette.Hairline,
            BorderThickness = new Thickness(1),
            Child = new TextBlock { Text = text, FontSize = 11, FontWeight = Microsoft.UI.Text.FontWeights.Medium, Opacity = accent ? 1 : 0.8 }
        };
    }

    private static Border Badge(string name, double size = 36)
    {
        var color = NexusPalette.BadgeInk(BadgeTint(name));
        return new Border
        {
            Width = size, Height = size, CornerRadius = new CornerRadius(size / 3.6), VerticalAlignment = VerticalAlignment.Top,
            Background = new SolidColorBrush(Windows.UI.Color.FromArgb(46, color.R, color.G, color.B)),
            Child = new TextBlock
            {
                Text = TeamsText.Initials(name), FontSize = size / 3, FontWeight = Microsoft.UI.Text.FontWeights.Bold,
                Foreground = new SolidColorBrush(color), HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center
            }
        };
    }

    private static Windows.UI.Color BadgeTint(string name)
    {
        var palette = new[]
        {
            Windows.UI.Color.FromArgb(255, 0x34, 0xD3, 0x99), Windows.UI.Color.FromArgb(255, 0x8E, 0xA2, 0xFF),
            Windows.UI.Color.FromArgb(255, 0xF4, 0xA2, 0x61), Windows.UI.Color.FromArgb(255, 0xC0, 0x84, 0xFC),
            Windows.UI.Color.FromArgb(255, 0x5E, 0xC8, 0xE5), Windows.UI.Color.FromArgb(255, 0xF8, 0x71, 0x71)
        };
        var hash = 0;
        foreach (var c in name) hash = (hash * 31 + c) & 0x7fffffff;
        return palette[hash % palette.Length];
    }

    private Border ProjectCard(ProjectInfo project)
    {
        var grid = new Grid { ColumnSpacing = 14 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.Children.Add(Badge(project.Name));

        var text = new StackPanel { Spacing = 3 };
        var title = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        title.Children.Add(new TextBlock { Text = project.Name, FontSize = 14.5, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold, TextTrimming = TextTrimming.CharacterEllipsis, VerticalAlignment = VerticalAlignment.Center });
                title.Children.Add(Pill(TeamsText.RoleLabel(project.MyRole)));
        text.Children.Add(title);
        text.Children.Add(new TextBlock
        {
            Text = TeamsText.Members(project.MemberCount) + " · " + TeamsText.Access(project.OrgName),
            FontSize = 12, Opacity = 0.62, TextWrapping = TextWrapping.Wrap
        });
        var folders = new StackPanel { Spacing = 2, Margin = new Thickness(0, 4, 0, 0) };
        foreach (var path in project.Folders)
        {
            var line = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6 };
            line.Children.Add(new FontIcon { Glyph = "", FontSize = 12, Opacity = 0.65, VerticalAlignment = VerticalAlignment.Center });
            var label = new TextBlock { FontSize = 12, TextTrimming = TextTrimming.CharacterEllipsis, VerticalAlignment = VerticalAlignment.Center };
            label.Inlines.Add(new Microsoft.UI.Xaml.Documents.Run { Text = TeamsText.FolderName(path), FontWeight = Microsoft.UI.Text.FontWeights.Medium });
            label.Inlines.Add(new Microsoft.UI.Xaml.Documents.Run { Text = "   " + TeamsText.ShortPath(path, 44), Foreground = NexusPalette.Muted });
            ToolTipService.SetToolTip(label, path);
            line.Children.Add(label);
            folders.Children.Add(line);
        }
        if (project.Folders.Count == 0)
        {
            var link = new HyperlinkButton { Content = "Link a folder on this computer", FontSize = 12, Padding = new Thickness(0, 2, 0, 2) };
            AutomationProperties.SetName(link, "Link a folder to " + project.Name);
            link.Click += async (_, _) => await LinkFolderToProjectAsync(project);
            folders.Children.Add(link);
        }
        text.Children.Add(folders);
        Grid.SetColumn(text, 1);
        grid.Children.Add(text);

        var share = TeamAction("Share", () => ShareProjectAsync(project), glyph: "");
        AutomationProperties.SetName(share, "Share " + project.Name);
        var more = new Button { Content = new FontIcon { Glyph = "", FontSize = 14 }, Padding = new Thickness(8, 6, 8, 6) };
        AutomationProperties.SetName(more, "More actions for " + project.Name);
        ToolTipService.SetToolTip(more, "More actions");
        more.Flyout = ProjectMenu(project);
        var actions = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6, VerticalAlignment = VerticalAlignment.Top };
        actions.Children.Add(share);
        actions.Children.Add(more);
        Grid.SetColumn(actions, 2);
        grid.Children.Add(actions);

        var card = new Border
        {
            Padding = new Thickness(16, 14, 14, 14),
            Margin = new Thickness(0, 0, 0, 8),
            CornerRadius = NexusTokens.RadiusMedium,
            BorderThickness = new Thickness(1),
            Background = ThemeService.Brush("CardBackgroundFillColorDefaultBrush", Windows.UI.Color.FromArgb(18, 255, 255, 255)),
            BorderBrush = NexusPalette.Hairline,
            Child = grid
        };
        AutomationProperties.SetName(card, project.Name + (project.Personal ? ", personal project" : ", " + project.OrgName + " project"));
        return card;
    }

    private MenuFlyout ProjectMenu(ProjectInfo project)
    {
        var menu = new MenuFlyout { Placement = FlyoutPlacementMode.BottomEdgeAlignedRight };
        MenuFlyoutItem Item(string label, string glyph, Func<Task> action, bool enabled = true)
        {
            var item = new MenuFlyoutItem { Text = label, Icon = new FontIcon { Glyph = glyph }, IsEnabled = enabled };
            item.Click += async (_, _) =>
            {
                try { await action(); }
                catch (Exception ex) { Notify(NxErrors.ForException("That didn't work. Try again.", ex, "projects"), true); }
            };
            return item;
        }
        var manage = TeamsText.CanManage(project.MyRole);
        menu.Items.Add(Item("Open chats", "", () => { OpenProjectInShell(project.Id); return Task.CompletedTask; }));
        menu.Items.Add(Item("Link a folder…", "", () => LinkFolderToProjectAsync(project)));
        menu.Items.Add(Item("Rename…", "", () => RenameProjectAsync(project), manage));
        if (project.Personal)
            menu.Items.Add(Item("Move to an organization…", "", () => MoveProjectAsync(project), manage));
        else
        {
            menu.Items.Add(Item("Move to another organization…", "", () => MoveProjectAsync(project), manage && _teams.Count > 1));
            menu.Items.Add(Item("Make personal…", "", () => MoveProjectAsync(project, personal: true), manage));
        }
        menu.Items.Add(new MenuFlyoutSeparator());
        var delete = Item("Delete project…", "", () => DeleteProjectAsync(project), manage);
        delete.Foreground = NexusPalette.Danger;
        menu.Items.Add(delete);
        return menu;
    }

    private static void OpenProjectInShell(string projectId)
    {
        if (MainWindow.Current is not { } window) return;
        window.OpenProject(projectId);
    }

    // After a change: reload this list and the sidebar's project switcher.
    private async Task ProjectsChangedAsync()
    {
        InvalidateSection("organizations");
        InvalidateSection("workspaces");
        await LoadSectionAsync(_section.Length > 0 ? _section : "projects", force: true);
        if (MainWindow.Current is { } window) await window.ReloadProjectsAsync();
    }

    // ---- Dialogs

    private ContentDialog TeamDialog(string title, UIElement content, string action, bool form = true, string close = "Cancel") => new()
    {
        Title = title,
        Content = new ScrollViewer { Content = content, MaxHeight = 560, HorizontalScrollBarVisibility = ScrollBarVisibility.Disabled, VerticalScrollBarVisibility = ScrollBarVisibility.Auto },
        PrimaryButtonText = action, CloseButtonText = close,
        DefaultButton = form ? ContentDialogButton.Primary : ContentDialogButton.Close, XamlRoot = XamlRoot
    };

    private static TextBlock Hint(string text) => new() { Text = text, FontSize = 12, Opacity = 0.68, TextWrapping = TextWrapping.Wrap };

    // A destination picker: Personal, then each organization you belong to.
    private ComboBox WhereChoice(string selectedOrg)
    {
        var where = new ComboBox { Header = "Where", HorizontalAlignment = HorizontalAlignment.Stretch };
        where.Items.Add(new ComboBoxItem { Content = "Personal", Tag = "" });
        foreach (var team in _teams.OrderBy(t => t.Name, StringComparer.OrdinalIgnoreCase))
            where.Items.Add(new ComboBoxItem { Content = team.Name + " (organization)", Tag = team.Id });
        where.SelectedItem = where.Items.OfType<ComboBoxItem>().FirstOrDefault(i => (i.Tag as string ?? "") == selectedOrg) ?? where.Items[0];
        AutomationProperties.SetName(where, "Where");
        return where;
    }

    private string TeamName(string orgId) => _teams.FirstOrDefault(t => t.Id == orgId).Name ?? "";

    // The folder row of a dialog: chosen path, Choose folder…, and the
    // capture consent when the folder isn't monitored yet.
    private sealed class FolderChoice
    {
        public readonly StackPanel View = new() { Spacing = 8 };
        public readonly TextBlock Path = new() { FontSize = 12.5, TextWrapping = TextWrapping.Wrap, Opacity = 0.85 };
        public readonly Button Choose = new() { Content = "Choose a folder…" };
        public readonly Button Clear = new() { Content = "Remove", Visibility = Visibility.Collapsed };
        public readonly CheckBox Consent = CaptureSetup.ConsentBox();
        public string Selected = "";
        public event Action? Changed;
        private readonly IReadOnlyList<string> _monitored;

        public FolderChoice(IReadOnlyList<string> monitored, string header, string empty)
        {
            _monitored = monitored;
            View.Children.Add(new TextBlock { Text = header, FontSize = 13 });
            Path.Text = empty;
            var row = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
            row.Children.Add(Choose);
            row.Children.Add(Clear);
            View.Children.Add(Path);
            View.Children.Add(row);
            Consent.Visibility = Visibility.Collapsed;
            View.Children.Add(Consent);
            AutomationProperties.SetName(Choose, "Choose a folder");
            Choose.Click += async (_, _) =>
            {
                if (await CaptureSetup.PickFolderAsync() is { Length: > 0 } folder) Set(folder);
            };
            Clear.Click += (_, _) => { Selected = ""; Path.Text = empty; Clear.Visibility = Visibility.Collapsed; Consent.Visibility = Visibility.Collapsed; Changed?.Invoke(); };
            Consent.Checked += (_, _) => Changed?.Invoke();
            Consent.Unchecked += (_, _) => Changed?.Invoke();
        }

        public bool Monitored => _monitored.Contains(Selected, StringComparer.OrdinalIgnoreCase);

        /// Ready unless a new folder still needs the person's consent.
        public bool Ready => Selected.Length == 0 || Monitored || Consent.IsChecked == true;

        public void Set(string folder)
        {
            Selected = folder;
            Path.Text = TeamsText.FolderName(folder) + "  ·  " + TeamsText.ShortPath(folder, 52);
            ToolTipService.SetToolTip(Path, folder);
            Choose.Content = "Choose another folder…";
            Clear.Visibility = Visibility.Visible;
            Consent.Visibility = Monitored ? Visibility.Collapsed : Visibility.Visible;
            Changed?.Invoke();
        }
    }

    private async Task<List<string>> MonitoredFoldersAsync()
    {
        var status = await Call(NxMethods.StatusGet);
        var list = new List<string>();
        if (status.Ok && status.Result is { } body && body.TryGetProperty("capture", out var capture))
            ReadPaths(capture, "approved_workspaces", list);
        return list;
    }

    /// Links a folder to a project; a folder Nexus doesn't monitor yet is
    /// added with the consent the dialog collected. Returns the error sentence, or "".
    private async Task<string> LinkFolderAsync(string projectId, string folder, bool monitored)
    {
        var result = await Call(NxMethods.WorkspacesAttach, monitored
            ? new { path = folder, project_id = projectId }
            : (object)new { path = folder, project_id = projectId, add = true, confirm = true });
        return result.Ok ? "" : TeamError(result);
    }

    // ---- New project

    private async Task NewProjectAsync() => await NewProjectAsync(null);

    private async Task NewProjectAsync(string? orgId, string folder = "")
    {
        var name = new TextBox { Header = "Project name", PlaceholderText = "For example: Mobile app", MaxLength = 200 };
        AutomationProperties.SetName(name, "Project name");
        var where = WhereChoice(orgId ?? "");
        var whereHint = Hint("");
        void Explain() => whereHint.Text = TeamsText.Access(TeamName((where.SelectedItem as ComboBoxItem)?.Tag as string ?? ""));
        Explain();
        where.SelectionChanged += (_, _) => Explain();
        var monitored = await MonitoredFoldersAsync();
        var choice = new FolderChoice(monitored, "Folder on this computer (optional)",
            "Pick the folder where your agents work on this project. You can also do this later.");
        if (folder.Length > 0) choice.Set(folder);
        if (name.Text.Length == 0 && folder.Length > 0) name.Text = TeamsText.FolderName(folder);
        var body = new StackPanel { Spacing = 14, Width = 440 };
        body.Children.Add(name);
        body.Children.Add(where);
        body.Children.Add(whereHint);
        if (_teams.Count == 0) body.Children.Add(Hint("Want to share it with others? Create an organization in Settings › Organizations; you can move the project there any time."));
        body.Children.Add(choice.View);
        var dialog = TeamDialog("New project", body, "Create project");
        void Validate() => dialog.IsPrimaryButtonEnabled = name.Text.Trim().Length > 0 && choice.Ready;
        Validate();
        name.TextChanged += (_, _) => Validate();
        choice.Changed += Validate;
        if (await dialog.ShowThemedAsync() != ContentDialogResult.Primary) return;
        var target = (where.SelectedItem as ComboBoxItem)?.Tag as string ?? "";
        var created = await Call(NxMethods.ProjectsCreate, target.Length > 0
            ? new { display_name = name.Text.Trim(), org_id = target }
            : (object)new { display_name = name.Text.Trim() });
        if (!created.Ok || created.Result is not { } projectJson || ProjectInfo.From(projectJson) is not { } project)
        {
            Notify(TeamError(created), true);
            return;
        }
        var message = $"Created {project.Name}" + (target.Length > 0 ? $" in {TeamName(target)}." : ".");
        if (choice.Selected.Length > 0)
        {
            var problem = await LinkFolderAsync(project.Id, choice.Selected, choice.Monitored);
            if (problem.Length > 0)
            {
                Notify(message + " The folder couldn't be linked: " + problem, true);
                await ProjectsChangedAsync();
                return;
            }
            message += $" Chats from {TeamsText.FolderName(choice.Selected)} now save here.";
        }
        Notify(message);
        await ProjectsChangedAsync();
    }

    // ---- Join with code (project or organization invitation)

    private async Task JoinWithCodeAsync()
    {
        var token = new TextBox { Header = "Invitation code", PlaceholderText = "Paste the code or invitation link", TextWrapping = TextWrapping.Wrap };
        AutomationProperties.SetName(token, "Invitation code");
        var body = new StackPanel { Spacing = 10, Width = 420 };
        body.Children.Add(token);
        body.Children.Add(Hint("Works for a project or an organization. The invitation has to be for the email you signed in with."));
        var dialog = TeamDialog("Join with a code", body, "Join");
        dialog.IsPrimaryButtonEnabled = false;
        token.TextChanged += (_, _) => dialog.IsPrimaryButtonEnabled = !string.IsNullOrWhiteSpace(token.Text);
        if (await dialog.ShowThemedAsync() != ContentDialogResult.Primary) return;
        var result = await Call(NxMethods.InvitesAccept, new { token = TeamsText.InviteCode(token.Text) });
        Notify(result.Ok ? TeamsText.Joined(result.Result) : TeamError(result), !result.Ok);
        if (result.Ok)
        {
            InvalidateSection("organizations");
            await ProjectsChangedAsync();
        }
    }

    // ---- Rename / Move / Delete

    private async Task RenameProjectAsync(ProjectInfo project)
    {
        var name = new TextBox { Header = "Project name", Text = project.Name, MaxLength = 200 };
        AutomationProperties.SetName(name, "Project name");
        var body = new StackPanel { Spacing = 10, Width = 400 };
        body.Children.Add(name);
        body.Children.Add(Hint("Everyone who can open the project sees the new name."));
        var dialog = TeamDialog($"Rename {project.Name}", body, "Rename");
        dialog.IsPrimaryButtonEnabled = false;
        name.TextChanged += (_, _) => dialog.IsPrimaryButtonEnabled = name.Text.Trim().Length > 0 && name.Text.Trim() != project.Name;
        name.Loaded += (_, _) => { name.Focus(FocusState.Programmatic); name.SelectAll(); };
        if (await dialog.ShowThemedAsync() != ContentDialogResult.Primary) return;
        var result = await Call(NxMethods.ProjectsRename, new { project_id = project.Id, display_name = name.Text.Trim() });
        Notify(result.Ok ? $"Renamed to {name.Text.Trim()}." : TeamError(result), !result.Ok);
        if (result.Ok) await ProjectsChangedAsync();
    }

    private async Task MoveProjectAsync(ProjectInfo project, bool personal = false)
    {
        var body = new StackPanel { Spacing = 12, Width = 440 };
        var explain = Hint("");
        ComboBox? where = null;
        if (personal)
        {
            explain.Text = TeamsText.MoveExplanation(project.Name, project.OrgName, "");
        }
        else
        {
            if (_teams.Count == 0)
            {
                body.Children.Add(Line("You're not in any organization yet."));
                body.Children.Add(Hint("Create one in Settings › Organizations (it takes a few seconds), then move the project there to share it with everyone in it."));
                var go = TeamDialog($"Move {project.Name}", body, "Open Organizations", form: true);
                if (await go.ShowThemedAsync() == ContentDialogResult.Primary) ShowSection("organizations");
                return;
            }
            where = new ComboBox { Header = "Organization", HorizontalAlignment = HorizontalAlignment.Stretch };
            AutomationProperties.SetName(where, "Organization");
            foreach (var team in _teams.Where(t => t.Id != project.OrgId).OrderBy(t => t.Name, StringComparer.OrdinalIgnoreCase))
                where.Items.Add(new ComboBoxItem { Content = team.Name, Tag = team.Id });
            where.SelectedIndex = 0;
            void Explain() => explain.Text = TeamsText.MoveExplanation(project.Name, project.OrgName, ((where.SelectedItem as ComboBoxItem)?.Content as string) ?? "");
            Explain();
            where.SelectionChanged += (_, _) => Explain();
            body.Children.Add(where);
        }
        body.Children.Add(explain);
        var dialog = TeamDialog(personal ? $"Make {project.Name} personal?" : $"Move {project.Name} to an organization", body, personal ? "Make personal" : "Move project", form: !personal);
        if (await dialog.ShowThemedAsync() != ContentDialogResult.Primary) return;
        var target = personal ? "" : (where?.SelectedItem as ComboBoxItem)?.Tag as string ?? "";
        var result = await Call(NxMethods.ProjectsSetOrg, new { project_id = project.Id, org_id = target });
        Notify(result.Ok
            ? (personal ? $"{project.Name} is personal now." : $"{project.Name} is now in {TeamName(target)}. Everyone there can open it.")
            : TeamError(result), !result.Ok);
        if (result.Ok) await ProjectsChangedAsync();
    }

    private async Task DeleteProjectAsync(ProjectInfo project)
    {
        var confirm = new TextBox { Header = $"Type “{project.Name}” to confirm", PlaceholderText = project.Name };
        AutomationProperties.SetName(confirm, "Type the project name to confirm");
        var body = new StackPanel { Spacing = 12, Width = 440 };
        body.Children.Add(Line(TeamsText.DeleteExplanation(project.Name, project.OrgName)));
        body.Children.Add(confirm);
        var dialog = TeamDialog($"Delete {project.Name}?", body, "Delete project", form: false);
        dialog.IsPrimaryButtonEnabled = false;
        confirm.TextChanged += (_, _) => dialog.IsPrimaryButtonEnabled = string.Equals(confirm.Text.Trim(), project.Name, StringComparison.OrdinalIgnoreCase);
        if (await dialog.ShowThemedAsync() != ContentDialogResult.Primary) return;
        var result = await Call(NxMethods.ProjectsDelete, new { project_id = project.Id, confirm = true });
        Notify(result.Ok ? $"Deleted {project.Name}." : TeamError(result), !result.Ok);
        if (result.Ok) await ProjectsChangedAsync();
    }

    // ---- Link a folder to a project

    private async Task LinkFolderToProjectAsync(ProjectInfo project)
    {
        var monitored = await MonitoredFoldersAsync();
        var body = new StackPanel { Spacing = 12, Width = 460 };
        body.Children.Add(Hint($"Chats your agents have in this folder are saved to {project.Name}" + (project.Personal ? "." : $", where everyone in {project.OrgName} can see shared memories.")));
        var others = monitored.Where(p => !project.Folders.Contains(p, StringComparer.OrdinalIgnoreCase)).ToList();
        var choice = new FolderChoice(monitored, "Folder", "No folder chosen yet.");
        if (others.Count > 0)
        {
            var list = new ComboBox { Header = "A folder Nexus already watches", PlaceholderText = "Choose a folder", HorizontalAlignment = HorizontalAlignment.Stretch };
            AutomationProperties.SetName(list, "A folder Nexus already watches");
            foreach (var path in others) list.Items.Add(new ComboBoxItem { Content = path, Tag = path });
            list.SelectionChanged += (_, _) => { if ((list.SelectedItem as ComboBoxItem)?.Tag is string chosen) choice.Set(chosen); };
            body.Children.Add(list);
            body.Children.Add(Hint("Or pick any folder on this computer:"));
        }
        body.Children.Add(choice.View);
        var dialog = TeamDialog($"Link a folder to {project.Name}", body, "Link folder");
        void Validate() => dialog.IsPrimaryButtonEnabled = choice.Selected.Length > 0 && choice.Ready;
        Validate();
        choice.Changed += Validate;
        if (await dialog.ShowThemedAsync() != ContentDialogResult.Primary) return;
        var problem = await LinkFolderAsync(project.Id, choice.Selected, choice.Monitored);
        Notify(problem.Length == 0 ? $"{TeamsText.FolderName(choice.Selected)} now saves to {project.Name}." : problem, problem.Length > 0);
        if (problem.Length == 0) await ProjectsChangedAsync();
    }

    // ---- Share

    private async Task ShareProjectAsync(ProjectInfo project)
    {
        var manage = TeamsText.CanManage(project.MyRole);
        var body = new StackPanel { Spacing = 14, Width = 460 };
        body.Children.Add(Hint(TeamsText.Access(project.OrgName) + (project.Personal && manage && _teams.Count > 0 ? " To share it with everyone in an organization, move it there." : "")));

        var feedback = new InfoBar { IsOpen = false, IsClosable = true };
        var people = new StackPanel { Spacing = 0 };
        var invites = new StackPanel { Spacing = 0 };
        if (manage)
        {
            var email = new TextBox { PlaceholderText = "name@company.com", MaxLength = 254, MinWidth = 180 };
            AutomationProperties.SetName(email, "Email address to add");
            var role = new ComboBox { MinWidth = 120 };
            AutomationProperties.SetName(role, "Role for the new person");
            foreach (var r in TeamsText.ProjectRoles(project.MyRole))
            {
                var item = new ComboBoxItem { Content = TeamsText.RoleLabel(r), Tag = r };
                ToolTipService.SetToolTip(item, TeamsText.RoleHelp(r));
                role.Items.Add(item);
            }
            role.SelectedIndex = 0;
            var add = new Button { Content = "Add" };
            Accent(add);
            AutomationProperties.SetName(add, "Add person");
            add.IsEnabled = false;
            email.TextChanged += (_, _) => add.IsEnabled = System.Net.Mail.MailAddress.TryCreate(email.Text.Trim(), out var a) && a.Address == email.Text.Trim();
            var addRow = new Grid { ColumnSpacing = 8 };
            addRow.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
            addRow.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            addRow.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
            addRow.Children.Add(email);
            Grid.SetColumn(role, 1);
            addRow.Children.Add(role);
            Grid.SetColumn(add, 2);
            addRow.Children.Add(add);
            body.Children.Add(new TextBlock { Text = "Add people by email", FontSize = 13, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold });
            body.Children.Add(addRow);
            body.Children.Add(feedback);
            add.Click += async (_, _) =>
            {
                add.IsEnabled = false;
                var address = email.Text.Trim();
                var chosen = (role.SelectedItem as ComboBoxItem)?.Tag as string ?? "EDITOR";
                var result = await Call(NxMethods.ProjectsMemberAdd, new { project_id = project.Id, email = address, role = chosen });
                ShowAddResult(feedback, result, address, chosen);
                if (result.Ok) { email.Text = ""; await ReloadPeople(); }
                add.IsEnabled = email.Text.Trim().Length > 0;
            };
            email.KeyDown += (_, e) =>
            {
                if (e.Key == Windows.System.VirtualKey.Enter && add.IsEnabled)
                {
                    e.Handled = true;
                    new Microsoft.UI.Xaml.Automation.Peers.ButtonAutomationPeer(add).Invoke();
                }
            };
        }

        body.Children.Add(new TextBlock { Text = "People with access", FontSize = 13, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold, Margin = new Thickness(0, 4, 0, 0) });
        body.Children.Add(people);
        if (manage)
        {
            body.Children.Add(new TextBlock { Text = "Pending invitations", FontSize = 13, FontWeight = Microsoft.UI.Text.FontWeights.SemiBold, Margin = new Thickness(0, 4, 0, 0) });
            body.Children.Add(invites);
        }

        async Task ReloadPeople()
        {
            people.Children.Clear();
            people.Children.Add(Hint("Loading…"));
            var members = await Call(NxMethods.ProjectsMembers, new { project_id = project.Id });
            people.Children.Clear();
            if (!members.Ok) { people.Children.Add(Hint(TeamError(members))); }
            else
            {
                foreach (var member in NxJson.Items(members.Result))
                    people.Children.Add(PersonRow(project, member, manage, feedback, ReloadPeople));
                if (!project.Personal)
                    people.Children.Add(ShareRow(Badge(project.OrgName, 28), $"Everyone in {project.OrgName}", "Members are editors, organization admins are admins", null));
            }
            if (!manage) return;
            invites.Children.Clear();
            var pending = await Call(NxMethods.ProjectsInvites, new { project_id = project.Id });
            invites.Children.Clear();
            if (!pending.Ok) { invites.Children.Add(Hint(TeamError(pending))); return; }
            var open = NxJson.Items(pending.Result).Where(i =>
                NxJson.Text(i, "accepted_at").Length == 0 && NxJson.Text(i, "revoked_at").Length == 0 &&
                (!DateTimeOffset.TryParse(NxJson.Text(i, "expires_at"), out var expiry) || expiry > DateTimeOffset.UtcNow)).ToList();
            if (open.Count == 0) invites.Children.Add(Hint("No pending invitations."));
            foreach (var invite in open) invites.Children.Add(InviteRow(project, invite, ReloadPeople));
        }

        var dialog = new ContentDialog
        {
            Title = $"Share {project.Name}",
            Content = new ScrollViewer { Content = body, MaxHeight = 600, HorizontalScrollBarVisibility = ScrollBarVisibility.Disabled, VerticalScrollBarVisibility = ScrollBarVisibility.Auto },
            CloseButtonText = "Done", DefaultButton = ContentDialogButton.Close, XamlRoot = XamlRoot
        };
        dialog.Opened += async (_, _) => await ReloadPeople();
        await dialog.ShowThemedAsync();
        await ProjectsChangedAsync();
    }

    private void ShowAddResult(InfoBar feedback, NxResponse result, string address, string role)
    {
        feedback.Content = null;
        if (!result.Ok || result.Result is not { } body)
        {
            feedback.Severity = InfoBarSeverity.Error;
            feedback.Title = "Couldn't add " + address;
            feedback.Message = TeamError(result);
            feedback.IsOpen = true;
            return;
        }
        if (NxJson.Text(body, "invited") == "true")
        {
            var invite = body.TryGetProperty("invite", out var i) ? i : default;
            var code = NxJson.Text(invite, "token");
            var id = NxJson.Text(invite, "id");
            if (id.Length > 0 && code.Length > 0) _createdInviteCodes[id] = code;
            feedback.Severity = InfoBarSeverity.Informational;
            feedback.Title = "Invite sent — share this code";
            feedback.Message = (NxJson.Text(body, "email_sent") == "true"
                ? $"We emailed {address}. They can also paste this code"
                : $"{address} doesn't have a Nexus account yet. Send them this code; they paste it") + " under Join with code after signing in with that email.";
            if (code.Length > 0) feedback.Content = CodeBox(code);
            feedback.IsOpen = true;
            return;
        }
        feedback.Severity = InfoBarSeverity.Success;
        feedback.Title = "Added";
        feedback.Message = $"{address} can now open the project as {TeamsText.RoleLabel(role).ToLowerInvariant()}.";
        feedback.IsOpen = true;
    }

    // A read-only invitation code with a Copy button.
    private FrameworkElement CodeBox(string code)
    {
        var box = new TextBox { Text = code, IsReadOnly = true, FontFamily = new FontFamily("Cascadia Mono, Consolas"), FontSize = 12 };
        AutomationProperties.SetName(box, "Invitation code");
        var copy = new Button { Content = "Copy" };
        AutomationProperties.SetName(copy, "Copy invitation code");
        copy.Click += (_, _) =>
        {
            var data = new DataPackage();
            data.SetText(code);
            Clipboard.SetContent(data);
            copy.Content = "Copied";
        };
        var grid = new Grid { ColumnSpacing = 8, Margin = new Thickness(0, 0, 0, 12) };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.Children.Add(box);
        Grid.SetColumn(copy, 1);
        grid.Children.Add(copy);
        return grid;
    }

    private static Border ShareRow(FrameworkElement badge, string title, string detail, FrameworkElement? actions)
    {
        var grid = new Grid { ColumnSpacing = 12 };
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        grid.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        badge.VerticalAlignment = VerticalAlignment.Center;
        grid.Children.Add(badge);
        var text = new StackPanel { Spacing = 1, VerticalAlignment = VerticalAlignment.Center };
        text.Children.Add(new TextBlock { Text = title, FontSize = 13, TextTrimming = TextTrimming.CharacterEllipsis });
        if (detail.Length > 0) text.Children.Add(new TextBlock { Text = detail, FontSize = 11.5, Opacity = 0.6, TextTrimming = TextTrimming.CharacterEllipsis });
        Grid.SetColumn(text, 1);
        grid.Children.Add(text);
        if (actions is not null)
        {
            actions.VerticalAlignment = VerticalAlignment.Center;
            Grid.SetColumn(actions, 2);
            grid.Children.Add(actions);
        }
        return new Border { Padding = new Thickness(0, 8, 0, 8), BorderThickness = new Thickness(0, 0, 0, 1), BorderBrush = NexusPalette.Hairline, Child = grid };
    }

    // An inline "are you sure" on a button (dialogs can't stack).
    private static Flyout ConfirmFlyout(string text, string action, Func<Task> run)
    {
        var flyout = new Flyout();
        var go = new Button { Content = action };
        go.Click += async (_, _) => { flyout.Hide(); await run(); };
        var stack = new StackPanel { Spacing = 10, MaxWidth = 280 };
        stack.Children.Add(new TextBlock { Text = text, TextWrapping = TextWrapping.Wrap, FontSize = 13 });
        stack.Children.Add(go);
        flyout.Content = stack;
        return flyout;
    }

    private Border PersonRow(ProjectInfo project, JsonElement member, bool manage, InfoBar feedback, Func<Task> reload)
    {
        var userId = NxJson.Text(member, "user_id");
        var role = NxJson.Text(member, "role").ToUpperInvariant();
        var name = NxJson.Text(member, "name");
        if (name.Length == 0 || name == userId) name = "Teammate";
        var email = NxJson.Text(member, "email");
        var you = userId == _meId;
        var title = name + (you ? " (you)" : "");
        var detail = email.Length > 0 && !email.Equals(name, StringComparison.OrdinalIgnoreCase) ? email : "";
        FrameworkElement actions;
        if (manage && !you && role != "OWNER")
        {
            var picker = new ComboBox { MinWidth = 110 };
            AutomationProperties.SetName(picker, "Role for " + name);
            foreach (var r in TeamsText.ProjectRoles(project.MyRole))
                picker.Items.Add(new ComboBoxItem { Content = TeamsText.RoleLabel(r), Tag = r });
            if (picker.Items.OfType<ComboBoxItem>().All(i => (string)i.Tag != role) && role.Length > 0)
                picker.Items.Add(new ComboBoxItem { Content = TeamsText.RoleLabel(role), Tag = role });
            picker.SelectedItem = picker.Items.OfType<ComboBoxItem>().FirstOrDefault(i => (string)i.Tag == role) ?? picker.Items[0];
            picker.SelectionChanged += async (_, _) =>
            {
                if ((picker.SelectedItem as ComboBoxItem)?.Tag is not string chosen || chosen == role) return;
                var result = await Call(NxMethods.ProjectsMemberRole, new { project_id = project.Id, user_id = userId, role = chosen });
                feedback.Content = null;
                feedback.Severity = result.Ok ? InfoBarSeverity.Success : InfoBarSeverity.Error;
                feedback.Title = result.Ok ? "Role changed" : "Couldn't change the role";
                feedback.Message = result.Ok ? $"{name} is now {TeamsText.RoleLabel(chosen).ToLowerInvariant()}." : TeamError(result);
                feedback.IsOpen = true;
                await reload();
            };
            var remove = new Button { Content = new FontIcon { Glyph = "", FontSize = 12 }, Padding = new Thickness(8, 6, 8, 6) };
            AutomationProperties.SetName(remove, "Remove " + name);
            ToolTipService.SetToolTip(remove, "Remove from project");
            remove.Flyout = ConfirmFlyout($"Remove {name} from {project.Name}?" + (project.Personal ? "" : $" If they're in {project.OrgName} they keep access through the organization."), "Remove", async () =>
            {
                var result = await Call(NxMethods.ProjectsMemberRemove, new { project_id = project.Id, user_id = userId });
                feedback.Content = null;
                feedback.Severity = result.Ok ? InfoBarSeverity.Success : InfoBarSeverity.Error;
                feedback.Title = result.Ok ? "Removed" : "Couldn't remove";
                feedback.Message = result.Ok ? $"{name} no longer has access." : TeamError(result);
                feedback.IsOpen = true;
                await reload();
            });
            actions = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6, Children = { picker, remove } };
        }
        else
        {
            actions = Pill(TeamsText.RoleLabel(role));
        }
        return ShareRow(Badge(name, 28), title, detail, actions);
    }

    private Border InviteRow(ProjectInfo project, JsonElement invite, Func<Task> reload)
    {
        var id = NxJson.Text(invite, "id");
        var email = NxJson.Text(invite, "email");
        var role = TeamsText.RoleLabel(NxJson.Text(invite, "role"));
        var expires = DateTimeOffset.TryParse(NxJson.Text(invite, "expires_at"), out var at)
            ? " · " + TeamsText.Expires(at, DateTimeOffset.UtcNow) : "";
        var actions = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 6 };
        if (_createdInviteCodes.TryGetValue(id, out var code))
        {
            var copy = new Button { Content = "Copy code" };
            copy.Click += (_, _) =>
            {
                var data = new DataPackage();
                data.SetText(code);
                Clipboard.SetContent(data);
                copy.Content = "Copied";
            };
            actions.Children.Add(copy);
        }
        var revoke = new Button { Content = "Revoke" };
        AutomationProperties.SetName(revoke, "Revoke invitation for " + email);
        revoke.Flyout = ConfirmFlyout($"Revoke the invitation for {email}? Their code stops working.", "Revoke", async () =>
        {
            await Call(NxMethods.ProjectsInviteRevoke, new { project_id = project.Id, invite_id = id });
            await reload();
        });
        actions.Children.Add(revoke);
        var icon = new Border
        {
            Width = 28, Height = 28, CornerRadius = new CornerRadius(8), Background = NexusPalette.UserFill,
            Child = new FontIcon { Glyph = "", FontSize = 12, Opacity = 0.75, HorizontalAlignment = HorizontalAlignment.Center, VerticalAlignment = VerticalAlignment.Center }
        };
        return ShareRow(icon, email.Length > 0 ? email : "Invitation", role + expires, actions);
    }
}
