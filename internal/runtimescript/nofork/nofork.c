// nofork PROGRAM [ARGS...] runs a solution as a single process. Threads stay allowed.
//
// `ulimit -v` limits one process, so with only one it limits the memory of the whole solution.
// The program also cannot trace or signal processes outside it, such as those of the test script, or change any file
// but its own stdout and stderr, so it cannot touch the results of other tests.
#define _GNU_SOURCE // O_PATH
#include <errno.h>
#include <fcntl.h>
#include <linux/audit.h>
#include <linux/filter.h>
#include <linux/landlock.h>
#include <linux/sched.h>
#include <linux/seccomp.h>
#include <stddef.h>
#include <stdio.h>
#include <sys/prctl.h>
#include <sys/syscall.h>
#include <unistd.h>

#if defined(__x86_64__)
#define NATIVE_ARCH AUDIT_ARCH_X86_64
#elif defined(__aarch64__)
#define NATIVE_ARCH AUDIT_ARCH_AARCH64
#else
#error "nofork: unsupported architecture"
#endif

#define LOAD(field) BPF_STMT(BPF_LD | BPF_W | BPF_ABS, offsetof(struct seccomp_data, field))
#define RETURN(action) BPF_STMT(BPF_RET | BPF_K, (action))
// Returns action when the loaded syscall number is nr.
#define ON_SYSCALL(nr, action) BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, (nr), 0, 1), RETURN(action)

// Allows writing to the open file fd under the ruleset.
static int allow_writing(int ruleset, int fd, __u64 access) {
  struct landlock_path_beneath_attr rule = {.allowed_access = access, .parent_fd = fd};
  if (syscall(__NR_landlock_add_rule, ruleset, LANDLOCK_RULE_PATH_BENEATH, &rule, 0) == 0) return 0;
  return errno == EBADFD ? 0 : -1; // pipes and sockets have no path, so the ruleset does not cover them
}

// Puts the process in its own Landlock domain, which cannot trace or write the memory of processes outside it.
static int enter_domain(void) {
  int abi = syscall(__NR_landlock_create_ruleset, NULL, 0, LANDLOCK_CREATE_RULESET_VERSION);
  __u64 write_access = LANDLOCK_ACCESS_FS_WRITE_FILE;
  // Truncating can be restricted from ABI 3 (Linux 6.2).
  if (abi >= 3) write_access |= LANDLOCK_ACCESS_FS_TRUNCATE;

  // Moving files between directories needs no mention: every ruleset forbids it.
  struct landlock_ruleset_attr rules = {
      .handled_access_fs = write_access | LANDLOCK_ACCESS_FS_REMOVE_DIR | LANDLOCK_ACCESS_FS_REMOVE_FILE |
                           LANDLOCK_ACCESS_FS_MAKE_CHAR | LANDLOCK_ACCESS_FS_MAKE_DIR | LANDLOCK_ACCESS_FS_MAKE_REG |
                           LANDLOCK_ACCESS_FS_MAKE_SOCK | LANDLOCK_ACCESS_FS_MAKE_FIFO |
                           LANDLOCK_ACCESS_FS_MAKE_BLOCK | LANDLOCK_ACCESS_FS_MAKE_SYM};
  // Signals can be confined to the domain from ABI 6 (Linux 6.12).
  if (abi >= 6) rules.scoped = LANDLOCK_SCOPE_SIGNAL;

  int ruleset = syscall(__NR_landlock_create_ruleset, &rules, sizeof(rules), 0);
  int null = open("/dev/null", O_PATH | O_CLOEXEC);
  if (ruleset < 0 || null < 0) return -1;
  // Programs may open /dev/stdout and /dev/stderr by name.
  if (allow_writing(ruleset, null, write_access) != 0 || allow_writing(ruleset, STDOUT_FILENO, write_access) != 0 ||
      allow_writing(ruleset, STDERR_FILENO, write_access) != 0)
    return -1;
  if (syscall(__NR_landlock_restrict_self, ruleset, 0) != 0) return -1;
  return close(ruleset);
}

// Makes every way of creating a process fail.
static int forbid_new_processes(void) {
  struct sock_filter filter[] = {
      // Syscall numbers differ between ABIs, so only the native one may be used.
      LOAD(arch),
      BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, NATIVE_ARCH, 1, 0),
      RETURN(SECCOMP_RET_KILL_PROCESS),
      LOAD(nr),
#ifdef __x86_64__
      // x32 calls report the x86_64 arch; their numbers have bit 30 set.
      BPF_JUMP(BPF_JMP | BPF_JGE | BPF_K, 0x40000000, 0, 1),
      RETURN(SECCOMP_RET_KILL_PROCESS),
#endif
#ifdef __NR_fork
      ON_SYSCALL(__NR_fork, SECCOMP_RET_ERRNO | EPERM),
#endif
#ifdef __NR_vfork
      ON_SYSCALL(__NR_vfork, SECCOMP_RET_ERRNO | EPERM),
#endif
      // clone3 passes its flags in memory, which a filter cannot read. ENOSYS makes libc fall back to clone.
      ON_SYSCALL(__NR_clone3, SECCOMP_RET_ERRNO | ENOSYS),
      // clone is allowed only for threads, which share the memory of the process.
      BPF_JUMP(BPF_JMP | BPF_JEQ | BPF_K, __NR_clone, 0, 3),
      LOAD(args[0]),
      BPF_JUMP(BPF_JMP | BPF_JSET | BPF_K, CLONE_THREAD, 1, 0),
      RETURN(SECCOMP_RET_ERRNO | EPERM),
      RETURN(SECCOMP_RET_ALLOW),
  };
  struct sock_fprog program = {sizeof(filter) / sizeof(filter[0]), filter};

  return prctl(PR_SET_SECCOMP, SECCOMP_MODE_FILTER, &program);
}

int main(int argc, char **argv) {
  if (argc < 2) {
    fprintf(stderr, "usage: nofork PROGRAM [ARGS...]\n");
    return 125;
  }
  // Landlock does not cover open files, and /usr/bin/time leaves the one with the peak memory open.
  if (syscall(__NR_close_range, STDERR_FILENO + 1, ~0U, 0) != 0) {
    perror("nofork: cannot close files");
    return 125;
  }
  // Never run the program without the restrictions. Both need no_new_privs when unprivileged.
  if (prctl(PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0) != 0 || enter_domain() != 0 || forbid_new_processes() != 0) {
    perror("nofork: cannot restrict the program");
    return 125;
  }
  execvp(argv[1], argv + 1);
  perror("nofork: cannot run the program");
  return 127;
}
