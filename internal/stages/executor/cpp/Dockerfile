FROM debian:trixie-slim

# lets the worker remove the images it replaces (constants.RuntimeImageLabel)
LABEL org.mini-maxit.runtime="true"

ARG DEBIAN_FRONTEND=noninteractive

# upgrade pulls security fixes the base image tag doesn't have yet
RUN apt-get update && apt-get upgrade -y && apt-get install -y --no-install-recommends \
    libstdc++6 ca-certificates time g++\
    && apt-get clean && rm -rf /var/lib/apt/lists/* /tmp/* /var/tmp/*

# runs solutions as a single process, see nofork.c
COPY nofork.c /usr/local/src/nofork.c
RUN gcc -static -O2 -Wall -Wextra -Werror -o /usr/local/bin/nofork /usr/local/src/nofork.c

COPY run_tests.sh /usr/local/bin/run_tests.sh
RUN chmod +x /usr/local/bin/run_tests.sh

RUN groupadd -g 1000 runner && useradd -u 1000 -g 1000 -M -s /usr/sbin/nologin runner
USER runner
WORKDIR /tmp
