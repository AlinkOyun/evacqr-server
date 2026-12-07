FROM nginx:1.27-alpine
COPY deployments/nginx.conf /etc/nginx/conf.d/default.conf
COPY web/shared /usr/share/nginx/html/shared
COPY web/guest /usr/share/nginx/html/guest
COPY web/admin /usr/share/nginx/html/admin
