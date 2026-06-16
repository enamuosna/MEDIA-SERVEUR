using System.Windows;
using System.Windows.Input;
using RtsFieldClient.ViewModels;

namespace RtsFieldClient.Views;

public partial class ServerConnectWindow : Window
{
    public ServerConnectWindow()
    {
        InitializeComponent();
    }

    protected override void OnPreviewKeyDown(KeyEventArgs e)
    {
        base.OnPreviewKeyDown(e);
        if (e.Key == Key.Enter && DataContext is ServerConnectViewModel vm && vm.ConnectCommand.CanExecute(null))
            vm.ConnectCommand.Execute(null);
    }
}
