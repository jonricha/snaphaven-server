#ifndef MACOS_UI_DARWIN_H
#define MACOS_UI_DARWIN_H

#ifdef __cplusplus
extern "C" {
#endif

// C/Objective-C functions invoked from Go
void sh_ui_init_and_show(void);
void sh_ui_show_tab(int tabIndex);
void sh_ui_refresh_state(const char *stateJSON, const void *qrPNG, int qrPNGLen);
void sh_ui_set_logs(const char *allLogs);
void sh_ui_append_log(const char *line);
void sh_ui_show_settings_feedback(const char *msg, int isError);
void sh_ui_activate_existing_instance(void);

// Go callbacks invoked from Objective-C
extern void go_sh_request_refresh(void);
extern void go_sh_refresh_network(void);
extern void go_sh_toggle_server(void);
extern void go_sh_restart_server(void);
extern void go_sh_open_photos_folder(void);
extern void go_sh_pick_sync_folder(void);
extern void go_sh_save_settings(char *folderOrg, char *grpcPort, int autoStart);
extern void go_sh_rename_device(char *serial, char *newName);
extern void go_sh_toggle_revoke_device(char *serial, int revoke);
extern void go_sh_delete_device(char *serial);
extern void go_sh_show_about(void);
extern void go_sh_quit_app(void);

#ifdef __cplusplus
}
#endif

#endif // MACOS_UI_DARWIN_H
