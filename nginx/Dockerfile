FROM nginx:alpine

# Copy NGINX configuration to the container
COPY nginx.conf /etc/nginx/conf.d/default.conf

# Fix the owner of the mounted audio_files folder when the container starts
COPY --chmod=755 40-audio-files-owner.sh /docker-entrypoint.d/

# Create directories for audio files
RUN mkdir -p /usr/share/nginx/html/audio_files && \
  mkdir -p /tmp/incoming && \
  chown nginx -R /usr/share/nginx/html/audio_files && \
  chown nginx:nginx -R /tmp/incoming
