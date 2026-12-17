#include "dot.hpp"
#include <numeric>

int dot(const std::array<int, 3>& left, const std::array<int, 3>& right) {
    return std::inner_product(left.begin(), left.end(), right.begin(), 0);
}
