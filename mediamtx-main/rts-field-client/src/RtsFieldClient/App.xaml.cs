using System.IO;
using System.Windows;
using System.Windows.Threading;
using RtsFieldClient.Services;
using RtsFieldClient.ViewModels;
using RtsFieldClient.Views;

namespace RtsFieldClient;

public partial class App : Application
{
    protected override void OnStartup(StartupEventArgs e)
    {
        base.OnStartup(e);

        // A field client must never die silently: log every unhandled error and
        // show a message instead of crashing to the desktop.
        DispatcherUnhandledException += OnDispatcherUnhandledException;
        AppDomain.CurrentDomain.UnhandledException += (_, args) =>
        {
            if (args.ExceptionObject is Exception ex)
                LogCrash(ex);
        };

        var services = new AppServices();

        // Step 1 — connect to the remote server (enter its IP + port). Only once
        // it answers do we open the login form. This makes the client portable:
        // a reporter points it at any RTS server on the network.
        var serverVm = new ServerConnectViewModel(services);
        var serverWin = new ServerConnectWindow { DataContext = serverVm };

        serverVm.Connected += () =>
        {
            // Step 2 — login.
            var loginVm = new LoginViewModel(services);
            var login = new LoginWindow { DataContext = loginVm };

            loginVm.LoggedIn += session =>
            {
                // Step 3 — studio.
                var mainVm = new MainViewModel(services, session);
                var main = new MainWindow { DataContext = mainVm };
                MainWindow = main;
                main.Closed += (_, _) => mainVm.Dispose();
                main.Show();
                login.Close();
            };

            login.Show();
            serverWin.Close();
        };

        serverWin.Show();
    }

    private void OnDispatcherUnhandledException(object sender, DispatcherUnhandledExceptionEventArgs e)
    {
        LogCrash(e.Exception);
        MessageBox.Show(
            "Une erreur est survenue :\n\n" + e.Exception.Message,
            "RTS Field Client",
            MessageBoxButton.OK,
            MessageBoxImage.Error);
        e.Handled = true;
    }

    private static void LogCrash(Exception ex)
    {
        try
        {
            var path = Path.Combine(Path.GetTempPath(), "rts_field_client_crash.log");
            File.AppendAllText(path, $"[{DateTime.Now:s}] {ex}\n\n");
        }
        catch
        {
            // best-effort logging
        }
    }
}
