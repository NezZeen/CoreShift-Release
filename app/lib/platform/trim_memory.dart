// Gives the memory the C heap holds free back to Linux.

import 'dart:ffi';
import 'dart:io';

typedef _TrimNative = Int32 Function(IntPtr pad);
typedef _Trim = int Function(int pad);

_Trim? _trim;
bool _looked = false;

/// Hands back to the system the memory glibc's malloc keeps free (malloc_trim).
/// What the engine, GTK and the GL driver allocate and free again while the
/// app starts stays with the process otherwise: 20 to 80 MB of the 240 to
/// 300 MB a window held a minute after starting, measured on Debian 12
/// (software GL), and as much again from one start to the next. Nothing on
/// other systems, or a C library without it (musl).
void releaseFreedMemory() {
  if (!Platform.isLinux) return;
  if (!_looked) {
    _looked = true;
    try {
      _trim = DynamicLibrary.process().lookupFunction<_TrimNative, _Trim>('malloc_trim');
    } catch (_) {
      // Not glibc.
    }
  }
  _trim?.call(0);
}
