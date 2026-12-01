using System.Text.Json;

namespace Nexus;

/// <summary>Persisted WinUI shell preferences under %LOCALAPPDATA%\Nexus\ui-prefs.json.</summary>
public static class AppPrefs
{
    private static readonly JsonSerializerOptions JsonOptions = new() { WriteIndented = true };

    public static PrefsData Data { get; private set; } = new();

    public static bool IsFirstRun { get; private set; }

    public static void Load()
    {
        try
        {
            var path = PrefsPath();
            if (!File.Exists(path))
            {
                IsFirstRun = true;
                Data = new PrefsData { SetupCompleted = false };
                return;
            }
            IsFirstRun = false;
            var json = File.ReadAllText(path);
            Data = JsonSerializer.Deserialize<PrefsData>(json) ?? new PrefsData();
            // Preferences from before the setup wizard existed belong to
            // someone already using Nexus: don't greet them with setup.
            Data.SetupCompleted ??= true;
        }
        catch (Exception ex)
        {
            Nexus.Core.Diagnostics.DiagLog.Warn("prefs", "could not read ui-prefs.json; using defaults", ex);
            IsFirstRun = false;
            Data = new PrefsData();
        }
    }

    public static void Save()
    {
        try
        {
            var path = PrefsPath();
            Directory.CreateDirectory(Path.GetDirectoryName(path)!);
            File.WriteAllText(path, JsonSerializer.Serialize(Data, JsonOptions));
        }
        catch (Exception ex)
        {
            // Best-effort; shell still works for this session.
            Nexus.Core.Diagnostics.DiagLog.Warn("prefs", "could not save ui-prefs.json", ex);
        }
    }

    public static void ApplyToShell(ShellState state)
    {
        if (Data.ProjectId.Length > 0)
        {
            state.SetProject(Data.ProjectId, Data.ProjectName, persist: false);
        }
        if (Data.MemoryScope.Length > 0)
        {
            state.MemoryScope = Data.MemoryScope;
        }
    }

    public static void CaptureFromShell(ShellState state)
    {
        Data.ProjectId = state.ProjectId;
        Data.ProjectName = state.ProjectName;
        Data.MemoryScope = state.MemoryScope;
        Save();
    }

    public static string LastNavTag
    {
        get => Data.LastNav;
        set
        {
            if (string.Equals(Data.LastNav, value, StringComparison.OrdinalIgnoreCase))
            {
                return;
            }
            Data.LastNav = value;
            Save();
        }
    }

    private static string PrefsPath()
    {
        var root = Nexus.Core.ProfilePaths.Folder(Environment.SpecialFolder.LocalApplicationData);
        return Path.Combine(root, "Nexus", "ui-prefs.json");
    }

    /// <summary>True once the setup wizard was finished or skipped.</summary>
    public static bool SetupCompleted
    {
        get => Data.SetupCompleted == true;
        set
        {
            Data.SetupCompleted = value;
            Save();
        }
    }

    public sealed class PrefsData
    {
        // null = written before the wizard existed (see Load).
        public bool? SetupCompleted { get; set; }
        // Installed version seen at the last start ("Updated to vX" toast).
        public string LastVersion { get; set; } = "";
        // macOS: the first-run "You're all set" screen was seen, and
        // "Move to Applications" was declined (Platform/MacWelcome.cs).
        public bool MacWelcomeSeen { get; set; }
        public bool MacMoveDeclined { get; set; }
        public string ProjectId { get; set; } = "";
        public string ProjectName { get; set; } = "";
        public string LastNav { get; set; } = "timeline";
        public string MemoryScope { get; set; } = "all";
        // Agent last chosen for a new chat (Home's start composer).
        public string LastStartAgent { get; set; } = "claude";
        // Crash reports: false = ask each time (the default), true = send
        // them automatically, anonymously.
        public bool AutoSendCrashReports { get; set; }
        // Appearance: "system" (follow Windows), "light" or "dark".
        public string Theme { get; set; } = "system";
        // Voice input (dictation) in chat boxes, and its language: a BCP-47
        // tag, or "" for the system language (Pages/VoiceInput.cs).
        public bool VoiceInput { get; set; } = true;
        public string VoiceLanguage { get; set; } = "";
        public Dictionary<string, string> ChatModels { get; set; } = new(StringComparer.OrdinalIgnoreCase);
        // "chat id|agent" -> model last used in that chat (bounded).
        public Dictionary<string, string> ChatModelsByChat { get; set; } = new(StringComparer.OrdinalIgnoreCase);
        // project id -> local folder last used for chats in that project
        public Dictionary<string, string> ProjectFolders { get; set; } = new(StringComparer.OrdinalIgnoreCase);
        // chat session id -> permission mode picked in its composer (ask,
        // edits, full). Chats without one use the default in Settings.
        public Dictionary<string, string> ChatPermissionModes { get; set; } = new(StringComparer.OrdinalIgnoreCase);
        // Desktop notifications for chats working in the background, shown
        // when the window isn't focused: all, approvals, off.
        public string AgentNotifications { get; set; } = "all";
        // Folders where agents ran that the person chose not to save chats
        // from (Settings › Workspaces & capture, "Ignore"). Never monitored.
        public List<string> IgnoredFolders { get; set; } = new();
    }
}
