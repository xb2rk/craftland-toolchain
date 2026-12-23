# product/editor — editor-behavior specs

Behavioral fixes for editor internals that are not compile-path and not
pure chrome. All specs here are currently **opt-in** (not in the default
active selection); enable deliberately and record why in the candidate
notes.

| Spec                     | Purpose                                                                                               | Notes                                                                                                                                                                                       |
| ------------------------ | ----------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `log-noise`              | At-source log filters (MapLoadingProgressNowait suppression, invalid-gfile description, Unity print). | The HandleLogMsg repetition part is superseded by the loader runtime module `log-method-filters` (same predicate, prototype wrap). This spec keeps the remaining source-level filters only. |
| `no-throttle`            | Disable Electron background throttling for editor windows (minimize freeze).                          | Editor-window only; no compile-path contact.                                                                                                                                                |
| `project-create-refresh` | Refresh the Project file list on CREATE after ImportSourceFile attaches children.                     | Editor-side only.                                                                                                                                                                           |

Retired from here: `warn-off` — the canonical implementation is the
loader runtime module `warn-off` (see `specs/retired/README.md`).
