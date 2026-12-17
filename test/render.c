// Select a DRM render node explicitly, draw to an offscreen framebuffer and read it back.
#include <EGL/egl.h>
#include <EGL/eglext.h>
#include <GLES2/gl2.h>
#include <gbm.h>
#include <fcntl.h>
#include <glob.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

#define CHECK(x) do { if (!(x)) { fprintf(stderr, "%s failed (EGL %#x)\n", #x, eglGetError()); return 1; } } while (0)
int main(void) {
    glob_t nodes = {0};
    CHECK(glob("/dev/dri/renderD[0-9]*", 0, NULL, &nodes) == 0);
    CHECK(nodes.gl_pathc == 1);
    const char *path = nodes.gl_pathv[0];
    int fd = open(path, O_RDWR | O_CLOEXEC);
    CHECK(fd >= 0);
    struct gbm_device *dev = gbm_create_device(fd);
    CHECK(dev);
    EGLDisplay d = eglGetPlatformDisplay(EGL_PLATFORM_GBM_KHR, dev, NULL);
    CHECK(eglInitialize(d, NULL, NULL));
    EGLint attrs[] = { EGL_SURFACE_TYPE, 0, EGL_RENDERABLE_TYPE, EGL_OPENGL_ES2_BIT, EGL_NONE };
    EGLConfig cfg;
    EGLint n;
    CHECK(eglChooseConfig(d, attrs, &cfg, 1, &n) && n);
    EGLint ctxattrs[] = { EGL_CONTEXT_CLIENT_VERSION, 2, EGL_NONE };
    EGLContext ctx = eglCreateContext(d, cfg, EGL_NO_CONTEXT, ctxattrs);
    CHECK(ctx && eglMakeCurrent(d, EGL_NO_SURFACE, EGL_NO_SURFACE, ctx));
    const char *renderer = (const char *)glGetString(GL_RENDERER);
    CHECK(renderer);
    printf("%s renderer=%s\n", path, renderer);
    CHECK(!strstr(renderer, "llvmpipe") && !strstr(renderer, "softpipe"));
    GLuint fb, rb;
    glGenFramebuffers(1, &fb);
    glBindFramebuffer(GL_FRAMEBUFFER, fb);
    glGenRenderbuffers(1, &rb);
    glBindRenderbuffer(GL_RENDERBUFFER, rb);
    glRenderbufferStorage(GL_RENDERBUFFER, GL_RGBA4, 16, 16);
    glFramebufferRenderbuffer(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_RENDERBUFFER, rb);
    CHECK(glCheckFramebufferStatus(GL_FRAMEBUFFER) == GL_FRAMEBUFFER_COMPLETE);
    glClearColor(1, 0, 1, 1);
    glClear(GL_COLOR_BUFFER_BIT);
    unsigned char pixel[4] = {0};
    glReadPixels(8, 8, 1, 1, GL_RGBA, GL_UNSIGNED_BYTE, pixel);
    CHECK(glGetError() == GL_NO_ERROR);
    CHECK(pixel[0] == 255 && !pixel[1] && pixel[2] == 255 && pixel[3] == 255);
    puts("PASS RGBA=255,0,255,255");
    glDeleteRenderbuffers(1, &rb);
    glDeleteFramebuffers(1, &fb);
    eglMakeCurrent(d, EGL_NO_SURFACE, EGL_NO_SURFACE, EGL_NO_CONTEXT);
    eglDestroyContext(d, ctx);
    eglTerminate(d);
    gbm_device_destroy(dev);
    close(fd);
    globfree(&nodes);
    return 0;
}
