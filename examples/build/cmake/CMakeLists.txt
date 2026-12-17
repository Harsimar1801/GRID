cmake_minimum_required(VERSION 3.18)
project(grid LANGUAGES C CXX)
file(GLOB sources CONFIGURE_DEPENDS src/*.c src/*.cpp)
add_library(grid STATIC ${sources})
